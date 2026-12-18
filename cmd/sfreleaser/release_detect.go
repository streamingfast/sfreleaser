package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kballard/go-shellquote"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/streamingfast/cli"
	. "github.com/streamingfast/cli"
	"github.com/streamingfast/cli/sflags"
)

var ReleaseDetectCmd = Command(releaseDetect,
	"detect",
	"Print the version to release from the changelog, nothing when there is none",
	Flags(func(flags *pflag.FlagSet) {
		flags.String("changelog-path", "CHANGELOG.md", "Path where to find the changelog file, defaults to the 'release.changelog-path' config value")
		flags.String("before", "", "Git revision of the changelog to compare with, a version already there is not released again, in GitHub Actions defaults to the commit before the push or the base of the pull request")
		flags.String("github-output", os.Getenv("GITHUB_OUTPUT"), "File receiving the 'version', 'is_release_pr' and 'preview_comment' GitHub Actions outputs")
	}),
	Description(`
		Decides whether a version should be released from the changelog.

		The version is the first versioned section of the changelog. Nothing is released when
		that version was already a section of the changelog at --before, or when its tag
		already exists. The command fails when the version is not the first section of the
		changelog, as the release notes are taken from the first section.

		The version is printed on standard output, the reason nothing is released on standard
		error.

		With --github-output, it also writes the GitHub Actions outputs 'version' (empty when
		nothing is released), 'is_release_pr' ('true', empty when nothing is released) and 'preview_comment', the
		Markdown announcing the version with its release notes, telling to wait for the current
		workflow run before merging (empty when nothing is released).

		On a GitHub Actions pull request that releases nothing, a release comment posted by an
		earlier run is edited to tell that merging no longer releases anything. It requires
		GITHUB_TOKEN (or GH_TOKEN), without it the comment is left untouched.
	`),
)

func releaseDetect(cmd *cobra.Command, _ []string) error {
	global := mustGetGlobal(cmd)
	cli.NoError(os.Chdir(global.WorkingDirectory), "Unable to change directory to %q", global.WorkingDirectory)

	changelogPath, err := filepath.Abs(global.ResolveFile(sflags.MustGetString(cmd, "changelog-path")))
	if err != nil {
		return fmt.Errorf("resolving changelog path: %w", err)
	}

	content, err := os.ReadFile(changelogPath)
	if err != nil {
		return fmt.Errorf("reading changelog: %w", err)
	}

	before := sflags.MustGetString(cmd, "before")
	if before == "" {
		if before, err = gitHubEventBaseRevision(os.Getenv("GITHUB_EVENT_NAME"), os.Getenv("GITHUB_EVENT_PATH")); err != nil {
			return err
		}
	}

	previous, err := changelogAt(before, changelogPath)
	if err != nil {
		return err
	}

	version, reason, err := detectRelease(string(content), previous, tagExists)
	if err != nil {
		return err
	}

	if reason != "" {
		fmt.Fprintln(os.Stderr, reason)
		withdrawReleaseComment(reason)
	}

	if output := sflags.MustGetString(cmd, "github-output"); output != "" {
		notes := ""
		if version != "" {
			notes = readReleaseNotes(changelogPath)
		}

		for _, out := range detectOutputs(version, notes, gitHubRunURL(), releaseTagsOnly(global)) {
			if err := writeGitHubOutput(output, out[0], out[1]); err != nil {
				return fmt.Errorf("writing GitHub output: %w", err)
			}
		}
	}

	if version != "" {
		fmt.Println(version)
	}

	return nil
}

func detectOutputs(version, notes, runURL string, tagOnly bool) [][2]string {
	if version == "" {
		return [][2]string{{"version", ""}, {"is_release_pr", ""}, {"preview_comment", ""}}
	}

	return [][2]string{{"version", version}, {"is_release_pr", "true"}, {"preview_comment", releaseComment{Version: version, Notes: notes, Status: releaseCommentPending, RunURL: runURL, TagOnly: tagOnly}.Markdown()}}
}

// releaseCommentStatus is where the draft flow of a release pull request stands, shown as a
// notice at the top of its comment.
type releaseCommentStatus int

const (
	// releaseCommentPending tells to wait, the draft flow is still running.
	releaseCommentPending releaseCommentStatus = iota
	// releaseCommentFailed tells not to merge, the draft flow failed.
	releaseCommentFailed
	// releaseCommentReady has no notice, the release is drafted and merging publishes it.
	releaseCommentReady
)

// releaseComment is the Markdown announcing the release a pull request makes when merged.
type releaseComment struct {
	Version string
	Notes   string
	Status  releaseCommentStatus
	// RunURL is the GitHub Actions run of the draft flow linked by the notice, if known.
	RunURL string
	// Steps are what publishing does, in Markdown.
	Steps []string
	// Problems are what the release commit misses, in Markdown.
	Problems []string
	// TagOnly is a release that is only its tag: nothing is built, drafted nor published.
	TagOnly bool
}

// Markdown renders the comment: the status notice, the steps of the release as a list and the
// release notes.
func (c releaseComment) Markdown() string {
	notes := c.Notes
	if notes == "" {
		notes = "_No release notes in the changelog._"
	}

	run := "workflow run"
	if c.RunURL != "" {
		run = fmt.Sprintf("[workflow run](%s)", c.RunURL)
	}

	var comment strings.Builder
	pending, failed := "The release is being drafted", "Drafting the release failed"
	if c.TagOnly {
		pending, failed = "The tag is being checked", "Checking the tag failed"
		fmt.Fprintf(&comment, "%s only tag %s\n\n", releaseCommentHeading, c.Version)
		comment.WriteString("> [!NOTE]\n> 🏷️ Tag only: nothing is built, no GitHub release is created and nothing is published.\n\n")
	} else if isPrereleaseVersion(c.Version) {
		fmt.Fprintf(&comment, "%s release %s (🧪 pre-release)\n\n", releaseCommentHeading, c.Version)
	} else {
		fmt.Fprintf(&comment, "%s release %s\n\n", releaseCommentHeading, c.Version)
	}

	switch c.Status {
	case releaseCommentPending:
		fmt.Fprintf(&comment, "> [!WARNING]\n> ⏳ %s, wait for the %s to complete before merging.\n\n", pending, run)
	case releaseCommentFailed:
		fmt.Fprintf(&comment, "> [!CAUTION]\n> ❌ %s, see the %s. Do not merge before it succeeds.\n\n", failed, run)
	}
	if len(c.Problems) > 0 {
		comment.WriteString("#### ⚠️ Preparation\n\n")
		for _, problem := range c.Problems {
			fmt.Fprintf(&comment, "- %s\n", problem)
		}
		comment.WriteString("\n")
	}
	for _, step := range c.Steps {
		fmt.Fprintf(&comment, "- %s\n", step)
	}
	if len(c.Steps) > 0 {
		comment.WriteString("\n")
	}
	fmt.Fprintf(&comment, "<details><summary>Release notes</summary>\n\n%s\n\n</details>", notes)

	return comment.String()
}

// releaseCommentHeading starts every release comment, see releaseComment.Markdown and
// noReleaseComment.
const releaseCommentHeading = "### Merging this PR will"

// noReleaseComment replaces the release comment of a pull request that no longer releases
// anything, reason being why.
func noReleaseComment(reason string) string {
	return fmt.Sprintf("%s not release anything\n\n> [!NOTE]\n> A release was announced here before, the changelog of this PR no longer makes one: %s.", releaseCommentHeading, strings.TrimSuffix(reason, "."))
}

// withdrawReleaseComment edits the release comment an earlier run posted on the pull request of
// the GitHub Actions event, if any, telling that merging no longer releases anything. Outside of
// an open pull request or without a GitHub token, it does nothing. A failure is only a warning.
func withdrawReleaseComment(reason string) {
	pullRequest, err := gitHubEventOpenPullRequest(os.Getenv("GITHUB_EVENT_NAME"), os.Getenv("GITHUB_EVENT_PATH"))
	repository := os.Getenv("GITHUB_REPOSITORY")
	if err != nil || pullRequest == 0 || repository == "" {
		return
	}

	if os.Getenv("GH_TOKEN") == "" {
		token := os.Getenv("GITHUB_TOKEN")
		if token == "" {
			fmt.Fprintln(os.Stderr, "No GITHUB_TOKEN, an earlier release comment on the pull request is left untouched")
			return
		}
		cli.NoError(os.Setenv("GH_TOKEN", token), "Unable to set GH_TOKEN")
	}

	output, _, err := maybeResultOf("gh api --paginate", shellquote.Join(fmt.Sprintf("repos/%s/issues/%d/comments", repository, pullRequest),
		"--jq", `.[] | select(.body | startswith("`+releaseCommentHeading+`")) | .id`))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Unable to list the comments of pull request #%d: %s\n", pullRequest, err)
		return
	}

	ids := strings.Fields(output)
	if len(ids) == 0 {
		return
	}

	commentURL := fmt.Sprintf("repos/%s/issues/comments/%s", repository, ids[len(ids)-1])
	if _, _, err := maybeResultOf("gh api --method PATCH", shellquote.Join(commentURL, "-f", "body="+noReleaseComment(reason))); err != nil {
		fmt.Fprintf(os.Stderr, "Unable to edit the release comment of pull request #%d: %s\n", pullRequest, err)
	}
}

// gitHubRunURL is the URL of the current GitHub Actions run, empty outside of GitHub Actions.
func gitHubRunURL() string {
	server, repository, runID := os.Getenv("GITHUB_SERVER_URL"), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_RUN_ID")
	if server == "" || repository == "" || runID == "" {
		return ""
	}

	return server + "/" + repository + "/actions/runs/" + runID
}

// gitHubEventBaseRevision is the revision a GitHub Actions event compares with, empty for an
// event without one, such as a manual run.
func gitHubEventBaseRevision(eventName, eventPath string) (string, error) {
	if eventName != "push" && eventName != "pull_request" {
		return "", nil
	}

	content, err := os.ReadFile(eventPath)
	if err != nil {
		return "", fmt.Errorf("reading GitHub event: %w", err)
	}

	var event struct {
		Before      string `json:"before"`
		PullRequest struct {
			Base struct {
				SHA string `json:"sha"`
			} `json:"base"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(content, &event); err != nil {
		return "", fmt.Errorf("decoding GitHub event: %w", err)
	}

	if eventName == "push" {
		return event.Before, nil
	}

	return event.PullRequest.Base.SHA, nil
}

// gitHubEventPullRequest is the number of the pull request of a GitHub Actions 'pull_request'
// event, and its merge commit when it was merged, zero for any other event.
func gitHubEventPullRequest(eventName, eventPath string) (number int, mergeCommit string, err error) {
	if eventName != "pull_request" {
		return 0, "", nil
	}

	content, err := os.ReadFile(eventPath)
	if err != nil {
		return 0, "", fmt.Errorf("reading GitHub event: %w", err)
	}

	var event struct {
		PullRequest struct {
			Number         int    `json:"number"`
			Merged         bool   `json:"merged"`
			MergeCommitSHA string `json:"merge_commit_sha"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(content, &event); err != nil {
		return 0, "", fmt.Errorf("decoding GitHub event: %w", err)
	}

	if !event.PullRequest.Merged {
		return event.PullRequest.Number, "", nil
	}

	return event.PullRequest.Number, event.PullRequest.MergeCommitSHA, nil
}

// gitHubEventOpenPullRequest is the number of the pull request of a GitHub Actions
// 'pull_request' event, zero for any other event and for a closed pull request.
func gitHubEventOpenPullRequest(eventName, eventPath string) (int, error) {
	if eventName != "pull_request" {
		return 0, nil
	}

	content, err := os.ReadFile(eventPath)
	if err != nil {
		return 0, fmt.Errorf("reading GitHub event: %w", err)
	}

	var event struct {
		Action      string `json:"action"`
		PullRequest struct {
			Number int `json:"number"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(content, &event); err != nil {
		return 0, fmt.Errorf("decoding GitHub event: %w", err)
	}

	if event.Action == "closed" {
		return 0, nil
	}

	return event.PullRequest.Number, nil
}

// detectRelease returns the version to release from the changelog content, or the reason
// nothing is released. previous is the changelog content before the push, empty when unknown.
func detectRelease(changelog, previous string, tagExists func(version string) bool) (version string, reason string, err error) {
	version, firstSection, err := changelogVersions(strings.NewReader(changelog))
	if err != nil {
		return "", "", fmt.Errorf("reading changelog: %w", err)
	}

	if version == "" {
		return "", "No versioned section in the changelog, nothing to release", nil
	}

	if previous != "" {
		// Any section counts, not only the first: a pull request branched before the latest
		// release has an older version on top, which is already in the base changelog.
		alreadyThere, err := changelogHasVersion(strings.NewReader(previous), version)
		if err != nil {
			return "", "", fmt.Errorf("reading previous changelog: %w", err)
		}

		if alreadyThere {
			return "", fmt.Sprintf("Version %s was already in the changelog before, nothing to release", version), nil
		}
	}

	if tagExists(version) {
		return "", fmt.Sprintf("Tag %s already exists, nothing to release", version), nil
	}

	if firstSection != version {
		return "", "", fmt.Errorf("%s must be the first section of the changelog, the release notes are taken from the first section", version)
	}

	return version, "", nil
}

// changelogAt is the changelog content at revision before, empty when there is no such revision
// (the zero SHA of a new branch) or the changelog did not exist then.
func changelogAt(before, changelogPath string) (string, error) {
	if before == "" || strings.Trim(before, "0") == "" {
		return "", nil
	}

	if _, _, err := maybeResultOf("git cat-file -e", "'"+before+"^{commit}'"); err != nil {
		return "", fmt.Errorf("commit %s given to --before is not in the repository, fetch it first (e.g. 'fetch-depth: 0' on 'actions/checkout')", before)
	}

	workingDirectory, err := os.Getwd()
	if err != nil {
		return "", err
	}

	relativePath, err := filepath.Rel(workingDirectory, changelogPath)
	if err != nil {
		return "", err
	}

	output, _, err := maybeResultOf("git show", "'"+before+":./"+relativePath+"'")
	if err != nil {
		return "", nil
	}

	return output, nil
}

func tagExists(version string) bool {
	_, _, err := maybeResultOf("git rev-parse -q --verify", "'refs/tags/"+version+"'")
	return err == nil
}
