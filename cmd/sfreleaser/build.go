package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/streamingfast/cli"
	. "github.com/streamingfast/cli"
	"github.com/streamingfast/cli/sflags"
	"go.uber.org/zap"
)

var BuildCmd = Command(nil,
	"build [<version>]",
	"Build the actual artifacts this project would produce on release",
	Description(`
		Based on the type of project your are building, perform the necessary step to perform
		a build of the artifacts of your project.

		How the build is performed and what build artifacts are produced depends on the choosen
		language and variant.

		Refer to 'sfreleaser releaser --help' for more information on the available options.
	`),
	ExamplePrefixed("sfreleaser build", `
		# Build for the current platform when no argument

		# Build for all platforms
		--all

		# Build for specific platform(s)
		--platform linux/arm64 --platform linux/amd64

		# Build for specific platform(s) (alternative syntax)
		-P linux/arm64 -P linux/amd64
	`),
	Flags(func(flags *pflag.FlagSet) {
		// Those are all provided by 'release' now! This means duplication at the config level for
		// build vs release, what a mess. How to deal with this? I don't want to break compatibility.
		flags.Bool("allow-dirty", false, "Perform release step even if Git is not clean, tries to configured used tool(s) to also allow dirty Git state")
		flags.StringArray("pre-build-hooks", nil, "Set of pre build hooks to run before run the actual building steps")
		flags.String("goreleaser-docker-image", "goreleaser/goreleaser-cross:v1.27", "Full Docker image used to run Goreleaser tool (which perform Go builds and GitHub releases (in all languages))")

		// Those default to empty on purpose, when unset the value configured on the 'release'
		// command is used instead, see [rustBuildModel].
		flags.StringArray("rust-crates", nil, "[Rust only] The list of crates to verify, defaults to the 'release.rust-crates' config value")
		flags.String("rust-cargo-publish-args", "", "[Rust only] The extra arguments to pass to 'cargo publish', defaults to the 'release.rust-cargo-publish-args' config value")
		flags.String("rust-cargo-publish-mode", "", "[Rust only] How the crates are published, defaults to the 'release.rust-cargo-publish-mode' config value")
		flags.String("builder", "", "What builds the binaries of a Go application, 'goreleaser-docker' or 'native', defaults to the 'release.builder' config value, else 'native'")
		flags.String("zig-path", "", "[native builder only] The zig binary to compile cgo code with, by default the pinned zig version is found on PATH or downloaded to the sfreleaser cache directory")
		flags.Bool("cgo-disabled", false, "Build the binaries with CGO_ENABLED=0, statically linked, also enabled by the 'release.cgo-disabled' config value")

		// Flag specific to build
		flags.Bool("all", false, "Build for all platforms (of the 'release.platforms' config value when set) and not your current machine")
		flags.StringArrayP("platform", "P", nil, "Run only for those platform (repeat --platform <value> for multiple platforms), platform are defined as 'os/arch' (e.g. 'linux/amd64', dash separator also accepted), use 'darwin' to build for macOS and 'windows' for Windows (if activated), must be within the 'release.platforms' config value when set, which is also what is built when no platform is given")
	}),
	Execute(func(cmd *cobra.Command, args []string) error {
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)

		go func() {
			<-sigs
			stopInterruptible()
			cli.Exit(1)
		}()

		if err := build(cmd, args); err != nil {
			// Return error normally, will hit OnCommandError right after
			return err
		}

		// Forces our exit handler (if any) to run
		cli.Exit(0)
		return nil
	}),
	cli.CommandOptionFunc(func(cmd *cobra.Command) {
		cmd.Deprecated = "use 'sfreleaser release package' to build the release artifacts (binaries, archives, .deb packages) of a Go application with the native builder, it keeps working for the other projects until they have an equivalent"
	}),
	OnCommandError(func(err error) {
		fmt.Println("The build failed with the following error:")
		fmt.Println()
		fmt.Println(err.Error())
		fmt.Println()

		fmt.Println("If the error is not super clear, you can use 'sfreleaser doctor' which")
		fmt.Println("list common errors and how to fix them.")

		cli.Exit(1)
	}),
)

func build(cmd *cobra.Command, args []string) error {
	global := mustGetGlobal(cmd)
	build := &BuildModel{Version: ""}
	if len(args) > 0 {
		build.Version = args[0]
		cli.NoError(validVersion(build.Version), "invalid version")
	}

	allowDirty := sflags.MustGetBool(cmd, "allow-dirty")
	goreleaserDockerImage := sflags.MustGetString(cmd, "goreleaser-docker-image")
	preBuildHooks := sflags.MustGetStringArray(cmd, "pre-build-hooks")

	build.populate(cmd, global)

	zlog.Debug("starting 'sfreleaser build'",
		zap.Inline(global),
		zap.Bool("allow_dirty", allowDirty),
		zap.String("goreleaser_docker_image", goreleaserDockerImage),
		zap.Strings("pre_build_hooks", preBuildHooks),
		zap.Reflect("build_model", build),
	)

	global.ensureValidForBuild()

	cli.NoError(os.Chdir(global.WorkingDirectory), "Unable to change directory to %q", global.WorkingDirectory)

	// Rust projects that are not Substreams have no Goreleaser artifacts to produce, building
	// them is about verifying that their crates would be publishable.
	if global.Language == LanguageRust && global.Variant != VariantSubstreams {
		return buildRustCrates(cmd, global, build.Version, allowDirty, preBuildHooks)
	}

	var targets []nativeTarget
	if build.Builder == BuilderNative {
		cli.Ensure(global.Language == LanguageGolang, "The native builder only builds Go projects, use '--builder=goreleaser-docker' for this project")

		if global.Variant == VariantApplication {
			ensureCommandExist("go", "The Go toolchain (https://go.dev/dl/) is required by the native builder.")

			// Before the hooks run, so that a wrong platform fails fast.
			var err error
			if targets, err = resolveNativeTargets(configuredPlatforms(), build.All, build.Platforms, runtime.GOOS, runtime.GOARCH); err != nil {
				return err
			}
		}
	} else {
		verifyTools(true)
	}

	// For simplicity in the code below
	version := build.Version
	fmt.Printf("Building %q ...\n", version)

	buildDirectory := global.BuildDirectory
	envFilePath := filepath.Join(buildDirectory, ".env.release")

	prepareBuildDirectory(global)
	if build.Builder != BuilderNative {
		configureGitHubTokenEnvFile(envFilePath)
	}

	if !allowDirty {
		ensureGitNotDirty()
	}

	if len(preBuildHooks) > 0 {
		fmt.Println()
		fmt.Printf("Executing %d pre-build hook(s)\n", len(preBuildHooks))
		executeHooks(preBuildHooks, buildDirectory, global, &ReleaseModel{Version: version})
	}

	if build.Builder == BuilderNative {
		// Like Goreleaser's library config, which skips every build.
		if global.Variant != VariantApplication {
			fmt.Println()
			fmt.Println("Go libraries have no binaries to build")
			return nil
		}

		return buildNativeArtifacts(global, build, targets)
	}

	if version != "" {
		fmt.Println()
		fmt.Println("Creating temporary tag so that goreleaser can work properly")
		createTemporaryTag(version)

		cli.ExitHandler(deleteTagExitHandlerID, func(_ int) {
			zlog.Debug("Deleting local temporary tag")
			deleteTemporaryTag(version)
		})
	}

	gitHubRelease := &GitHubReleaseModel{
		AllowDirty:           allowDirty,
		EnvFilePath:          envFilePath,
		GoreleaserConfigPath: filepath.Join(buildDirectory, "goreleaser.yaml"),
		GoreleaserImageID:    goreleaserDockerImage,
	}

	if global.Language == LanguageRust && global.Variant == VariantSubstreams {
		fmt.Println()
		fmt.Println("Building Substreams package (.spkg)")
		buildSubstreamsPackage(global)
	}

	fmt.Println()
	fmt.Printf("Building artifacts using image %q\n", goreleaserDockerImage)
	buildArtifacts(global, build, gitHubRelease)

	return nil
}

// buildRustCrates performs the 'build' command for a Rust project that is not a Substreams one.
// There is no binary to cross-compile for those, so the build consists in running the pre-build
// hooks and then verifying, through 'cargo publish --dry-run', that the configured crates would
// be publishable as-is.
func buildRustCrates(cmd *cobra.Command, global *GlobalModel, version string, allowDirty bool, preBuildHooks []string) error {
	if global.Variant == VariantApplication {
		fmt.Println(dedent(`
			**Warning** 'sfreleaser' does not build binaries for Rust 'application' projects, it does
			not know how to cross-compile Rust today. Use 'pre-build-hooks' to build them yourself and
			'upload-extra-assets' (on 'sfreleaser release') to attach them to the release.
		`))
		fmt.Println()
	}

	rust := rustBuildModel(cmd)
	if len(rust.Crates) == 0 {
		fmt.Println(dedent(`
			No crate configured through the 'release.rust-crates' config value, there is nothing to
			build nor verify for this project.
		`))

		return nil
	}

	verifyRustTools()
	rust.SinglePublishInvocation = resolveRustCratesSinglePublishInvocation(rust.CratesPublishMode)

	buildDirectory := global.BuildDirectory
	prepareBuildDirectory(global)

	if !allowDirty {
		ensureGitNotDirty()
	}

	if len(preBuildHooks) > 0 {
		fmt.Println()
		fmt.Printf("Executing %d pre-build hook(s)\n", len(preBuildHooks))
		executeHooks(preBuildHooks, buildDirectory, global, &ReleaseModel{Rust: rust})
	}

	fmt.Println()
	fmt.Printf("Verifying that the %d configured crate(s) can be published\n", len(rust.Crates))
	if version != "" {
		verifyRustCratesPreparation(rust, version)
	}
	verifyRustCratesPublish(rust, allowDirty)

	return nil
}

// rustBuildModel reads the Rust crates configuration for the 'build' command. Each value falls
// back on its 'release' scoped counterpart when unset, so that a '.sfreleaser' file only needs to
// configure the crates once, under its 'release' section.
func rustBuildModel(cmd *cobra.Command) *RustReleaseModel {
	crates := sflags.MustGetStringArray(cmd, "rust-crates")
	if len(crates) == 0 {
		crates = viper.GetStringSlice("release.rust-crates")
	}

	publishArgs := sflags.MustGetString(cmd, "rust-cargo-publish-args")
	if publishArgs == "" {
		publishArgs = viper.GetString("release.rust-cargo-publish-args")
	}

	publishMode := sflags.MustGetString(cmd, "rust-cargo-publish-mode")
	if publishMode == "" {
		publishMode = viper.GetString("release.rust-cargo-publish-mode")
	}

	cli.NoError(validateRustCratesPublishMode(publishMode), "Invalid 'rust-cargo-publish-mode' config value")

	return &RustReleaseModel{
		CargoPublishArgs:  unquotedFlatten(publishArgs),
		Crates:            crates,
		CratesPublishMode: publishMode,
	}
}

func buildSubstreamsPackage(global *GlobalModel) {
	// Run substreams build to generate the .spkg file
	fmt.Println("Running 'substreams build' to generate .spkg file...")
	run("substreams", "build")

	fmt.Println("✓ Substreams package (.spkg) built successfully")
}

func selectSubstreamsPackageForRelease(version string) (string, error) {
	// List all .spkg files in current directory
	spkgFiles, err := filepath.Glob("*.spkg")
	if err != nil {
		return "", fmt.Errorf("failed to list .spkg files: %w", err)
	}

	if len(spkgFiles) == 0 {
		return "", fmt.Errorf("no .spkg files found in current directory")
	}

	// Try to match by version
	var matchedFiles []string
	for _, file := range spkgFiles {
		if strings.Contains(file, version) {
			matchedFiles = append(matchedFiles, file)
		}
	}

	if len(matchedFiles) == 1 {
		fmt.Printf("Found .spkg file matching version %s: %s\n", version, matchedFiles[0])
		return matchedFiles[0], nil
	}

	if len(matchedFiles) == 0 {
		return "", fmt.Errorf("no .spkg files match version %s, available files: %v", version, spkgFiles)
	}

	return "", fmt.Errorf("multiple .spkg files match version %s, cannot determine which to use: %v", version, matchedFiles)
}

// buildNativeArtifacts builds the selected binaries with the native builder into
// '<build directory>/dist/<target>/<binary>'.
func buildNativeArtifacts(global *GlobalModel, build *BuildModel, targets []nativeTarget) error {
	// Like Goreleaser: a versioned build stamps the version without its 'v', a snapshot the
	// latest tag as is.
	version := strings.TrimPrefix(build.Version, "v")
	if version == "" {
		version = nativeSnapshotVersion()
	}

	fmt.Println()
	fmt.Printf("Building %d target(s) with the native builder\n", len(targets))

	return runInterruptible(func(ctx context.Context) error {
		_, err := nativeBuild(ctx, nativeBuildOptions{
			Binary:      global.Binary,
			Version:     version,
			CgoDisabled: build.CgoDisabled,
			Targets:     targets,
			OutputDir:   filepath.Join(global.BuildDirectory, "dist"),
			ZigPath:     build.ZigPath,
		})
		return err
	})
}
