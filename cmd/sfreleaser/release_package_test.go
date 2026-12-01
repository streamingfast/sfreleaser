package main

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_debDevVersion(t *testing.T) {
	commit := gitCommit{Time: time.Date(2026, 12, 1, 19, 33, 36, 0, time.UTC), ShortSHA: "ea3851b7"}

	assert.Equal(t, "0.0.0~20261201193336.ea3851b7", debDevVersion(commit))

	commit.Dirty = true
	assert.Equal(t, "0.0.0~20261201193336.ea3851b7.dirty", debDevVersion(commit))

	later := gitCommit{Time: commit.Time.Add(time.Hour), ShortSHA: "00000000"}
	assert.Less(t, debDevVersion(commit), debDevVersion(later), "commit order wins over the hash")
}

func Test_debDevVersion_isDebianVersion(t *testing.T) {
	version := debDevVersion(gitCommit{Time: time.Now(), ShortSHA: "ea3851b7", Dirty: true})

	packages, err := buildDebPackages(t.Context(), debOptions{
		Name:      "app",
		Version:   version,
		Config:    debConfigOptions{Name: "app", Maintainer: "Jane <jane@example.com>", Dir: filepath.Join(t.TempDir(), "none")},
		Binaries:  writeFakeBinaries(t, "linux-amd64"),
		OutputDir: t.TempDir(),
	})
	require.NoError(t, err)
	require.Len(t, packages, 1)

	assert.Contains(t, debControl(t, packages[0].Path), "Version: "+version+"\n")
}

func Test_debConfigFor_local(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("Permission is hereby granted, free of charge, to any person"), 0o644))

	readme, license := "README.md", "LICENSE"
	require.NoError(t, os.WriteFile(filepath.Join(dir, readme), []byte("# app\n"), 0o644))

	// 'gh' is not on the PATH: a local package must not even try to reach GitHub.
	t.Setenv("PATH", t.TempDir())

	global := &GlobalModel{Owner: "acme", Project: "app", Binary: "app", ConfigRoot: dir}
	options, err := debConfigFor(global, &ReleaseModel{
		Local:               true,
		DebMaintainer:       "Jane <jane@example.com>",
		DebDir:              "packaging/deb",
		ReadmeRelativePath:  &readme,
		LicenseRelativePath: &license,
	})
	require.NoError(t, err)

	assert.Equal(t, "app", options.Description, "falls back on the binary name")
	assert.Equal(t, "MIT", options.License)
	assert.Empty(t, options.Homepage, "no GitHub homepage")

	options, err = debConfigFor(global, &ReleaseModel{
		Local:         true,
		DebMaintainer: "Jane <jane@example.com>",
		DebHomepage:   "https://example.com",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://example.com", options.Homepage)

	options, err = debConfigFor(global, &ReleaseModel{DebMaintainer: "Jane <jane@example.com>"})
	require.NoError(t, err)
	assert.Equal(t, "https://github.com/acme/app", options.Homepage, "a release still defaults to GitHub")
}

func Test_copyArtifacts(t *testing.T) {
	build := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(build, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
		return path
	}

	target := nativeTargetByID("linux-amd64")
	artifacts := nativeReleaseArtifacts{
		Binaries:  map[string]string{"linux-amd64": write("linux-amd64/app", "bin")},
		Packages:  []debPackage{{Target: target, Name: "app_1.2.3_amd64.deb", Path: write("app_1.2.3_amd64.deb", "deb")}},
		Archives:  []nativeArchive{{Target: target, Name: "app_linux_x86_64.tar.gz", Path: write("app_linux_x86_64.tar.gz", "tar")}},
		Checksums: write("checksums.txt", "sums"),
	}

	output := filepath.Join(t.TempDir(), "out")
	require.NoError(t, os.MkdirAll(output, 0o755))
	for _, name := range []string{"app_1.0.0_amd64.deb", "app_1.0.0_arm64.deb", "other_1.0.0_amd64.deb"} {
		require.NoError(t, os.WriteFile(filepath.Join(output, name), nil, 0o644))
	}

	copied, err := copyArtifacts(output, &GlobalModel{Binary: "app"}, artifacts)
	require.NoError(t, err)

	assert.Equal(t, []string{
		filepath.Join(output, "app_1.2.3_amd64.deb"),
		filepath.Join(output, "app_linux_x86_64.tar.gz"),
		filepath.Join(output, "checksums.txt"),
		filepath.Join(output, "linux-amd64", "app"),
	}, copied)

	assert.NoFileExists(t, filepath.Join(output, "app_1.0.0_amd64.deb"), "older package of the same architecture")
	assert.FileExists(t, filepath.Join(output, "app_1.0.0_arm64.deb"), "other architecture")
	assert.FileExists(t, filepath.Join(output, "other_1.0.0_amd64.deb"), "other package")

	info, err := os.Stat(filepath.Join(output, "linux-amd64", "app"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
}

// Test_nativeBuild_subdirectory verifies a project living in a subdirectory of a Go module, the
// 'go.mod' being the subdirectory's own or the parent's.
func Test_nativeBuild_subdirectory(t *testing.T) {
	for name, goMod := range map[string]string{"own module": "mon/go.mod", "parent module": "go.mod"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write := func(path, content string) {
				require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, path), []byte(content), 0o644))
			}

			write(goMod, "module example.com/op\n\ngo 1.26\n")
			write("mon/cmd/tool/main.go", "package main\n\nvar version = \"dev\"\n\nfunc main() { println(version) }\n")
			t.Chdir(filepath.Join(root, "mon"))

			binaries, err := nativeBuild(t.Context(), nativeBuildOptions{
				Binary:      "tool",
				Version:     "1.2.3",
				CgoDisabled: true,
				Targets:     []nativeTarget{nativeTargetByID("linux-amd64")},
				OutputDir:   t.TempDir(),
			})
			require.NoError(t, err)

			file, err := elf.Open(binaries["linux-amd64"])
			require.NoError(t, err)
			defer file.Close()
			assert.Equal(t, elf.EM_X86_64, file.Machine)
		})
	}
}

func Test_gitCommitInfo_ignoresOutputDirectory(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = root
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, string(output))
	}

	git("init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o644))
	git("add", "-A")
	git("commit", "-q", "-m", "init")

	t.Chdir(root)
	assert.False(t, gitCommitInfo("").Dirty)

	output := filepath.Join(root, "dist")
	require.NoError(t, os.MkdirAll(output, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(output, "app.deb"), nil, 0o644))

	assert.True(t, gitCommitInfo("").Dirty, "an untracked directory is a change")
	assert.False(t, gitCommitInfo(output).Dirty, "unless it is the output directory")
	assert.True(t, gitCommitInfo(filepath.Join(root, "other")).Dirty)

	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main // changed\n"), 0o644))
	assert.True(t, gitCommitInfo(output).Dirty, "a real change still is")
	assert.NotEqual(t, "nogit", gitCommitInfo(output).ShortSHA)
}
