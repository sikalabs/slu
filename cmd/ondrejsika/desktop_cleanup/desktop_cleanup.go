package desktop_cleanup

import (
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	parentcmd "github.com/sikalabs/slu/cmd/ondrejsika"
	"github.com/sikalabs/slu/utils/docker_utils"
	"github.com/sikalabs/slu/utils/exec_utils"
	"github.com/spf13/cobra"
)

var FlagDryRun bool
var FlagYesGoBuildCache bool
var FlagYesGoPkgModCache bool
var FlagYesGoCleanModCache bool
var FlagYesYarnCache bool
var FlagTerraformPluginDir bool
var FlagBrewCache bool
var FlagBrewCleanup bool
var FlagNoDockerPrune bool
var FlagVirtualEnvs bool
var FlagNotionCache bool

type rmTask struct {
	pattern string   // glob relative to home dir
	paths   []string // resolved absolute paths
	size    int64
}

type shTask struct {
	bin    string // required binary
	script string
}

var Cmd = &cobra.Command{
	Use:   "desktop-cleanup",
	Short: "Clean up caches on desktop",
	Args:  cobra.NoArgs,
	Run: func(c *cobra.Command, args []string) {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatalln(err)
		}

		var rmPatterns []string
		var shTasks []shTask
		registerRm := func(p string) { rmPatterns = append(rmPatterns, p) }
		registerSh := func(bin, script string) { shTasks = append(shTasks, shTask{bin, script}) }

		// Prepare cleanup
		registerRm(".minikube/cache")
		registerRm(".kube/cache")
		registerRm(".cache/puppeteer")
		registerRm("Library/Caches/Cypress")
		registerRm(".npm/_cacache")
		if FlagYesYarnCache {
			registerRm("Library/Caches/Yarn/*")
		}
		registerRm("Library/Caches/pip/*")
		if FlagYesGoBuildCache {
			registerRm("Library/Caches/go-build/*")
		}
		if FlagBrewCache {
			registerRm("Library/Caches/Homebrew/*")
		}
		if FlagBrewCleanup {
			registerSh("brew", "brew cleanup --prune=all")
		}
		if FlagYesGoPkgModCache {
			registerRm("go/pkg/mod/cache/*")
		}
		if FlagYesGoCleanModCache {
			registerSh("go", "go clean -modcache")
		}
		registerRm(".nvm/.cache/*")
		if FlagTerraformPluginDir {
			registerRm(".terraform-plugin-cache/*")
		}
		registerRm("Library/Caches/goimports")
		registerRm("Library/Caches/lima")
		registerRm(".docker/scout/sbom")
		if FlagVirtualEnvs {
			registerRm(".local/share/virtualenvs/*")
		}
		if FlagNotionCache {
			registerRm("Library/Application Support/Notion/Partitions/notion/Service Worker/CacheStorage")
		}
		if !FlagNoDockerPrune {
			if dockerUp, _ := docker_utils.Ping(); dockerUp {
				registerSh("docker", "docker system prune --force")
			}
		}

		// Resolve globs & compute sizes
		var rmTasks []rmTask
		var total int64
		for _, pattern := range rmPatterns {
			matches, err := filepath.Glob(filepath.Join(home, pattern))
			if err != nil {
				log.Fatalln(err)
			}
			if len(matches) == 0 {
				continue
			}
			t := rmTask{pattern: pattern, paths: matches}
			for _, m := range matches {
				t.size += dirSize(m)
			}
			total += t.size
			rmTasks = append(rmTasks, t)
		}
		var shTasksAvailable []shTask
		for _, t := range shTasks {
			if _, err := exec.LookPath(t.bin); err != nil {
				fmt.Printf("skip (%s not found): %s\n", t.bin, t.script)
				continue
			}
			shTasksAvailable = append(shTasksAvailable, t)
		}

		// Review cleanup plan
		if len(rmTasks) == 0 && len(shTasksAvailable) == 0 {
			fmt.Println("Nothing to clean up")
			return
		}
		for _, t := range rmTasks {
			fmt.Printf("%10s  rm -rf ~/%s\n", humanSize(t.size), t.pattern)
		}
		for _, t := range shTasksAvailable {
			fmt.Printf("%10s  %s\n", "", t.script)
		}
		fmt.Printf("%10s  total (excluding commands)\n", humanSize(total))

		if FlagDryRun {
			return
		}

		fmt.Println("Wait for 10 seconds... cancel using ctrl+c")
		time.Sleep(10 * time.Second)

		// Do cleanup, continue on errors
		var errs []string
		for _, t := range rmTasks {
			for _, p := range t.paths {
				if err := os.RemoveAll(p); err != nil {
					errs = append(errs, err.Error())
				}
			}
		}
		for _, t := range shTasksAvailable {
			fmt.Println("+", t.script)
			if err := exec_utils.ExecShHomeOut(t.script); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %s", t.script, err))
			}
		}

		fmt.Printf("Freed %s (excluding commands)\n", humanSize(total))
		if len(errs) > 0 {
			fmt.Fprintln(os.Stderr, "Errors:\n  "+strings.Join(errs, "\n  "))
			os.Exit(1)
		}
	},
}

func init() {
	parentcmd.Cmd.AddCommand(Cmd)
	Cmd.Flags().BoolVar(
		&FlagDryRun,
		"dry-run",
		false,
		"Only show what would be cleaned up",
	)
	Cmd.Flags().BoolVar(
		&FlagYesGoBuildCache,
		"go-build-cache",
		false,
		"Cleanup Go build cache (rm -rf ~/Library/Caches/go-build/*)",
	)
	Cmd.Flags().BoolVar(
		&FlagYesGoPkgModCache,
		"go-pkg-mod-cache",
		false,
		"Cleanup Go module download cache (rm -rf ~/go/pkg/mod/cache/*)",
	)
	Cmd.Flags().BoolVar(
		&FlagYesGoCleanModCache,
		"go-clean-modcache",
		false,
		"Cleanup Go module cache (go clean -modcache)",
	)
	Cmd.Flags().BoolVar(
		&FlagYesYarnCache,
		"yarn-cache",
		false,
		"Cleanup Yarn cache (rm -rf ~/Library/Caches/Yarn/*)",
	)
	Cmd.Flags().BoolVar(
		&FlagTerraformPluginDir,
		"terraform-plugin-dir",
		false,
		"Remove Terraform providers dir (rm -rf ~/.terraform-plugin-cache/*)",
	)
	Cmd.Flags().BoolVar(
		&FlagBrewCache,
		"brew-cache",
		false,
		"Cleanup Brew cache (rm -rf ~/Library/Caches/Homebrew/*)",
	)
	Cmd.Flags().BoolVar(
		&FlagBrewCleanup,
		"brew-cleanup",
		false,
		"Cleanup Brew (brew cleanup --prune=all)",
	)
	Cmd.Flags().BoolVar(
		&FlagNoDockerPrune,
		"no-docker-prune",
		false,
		"Do not run docker system prune",
	)
	Cmd.Flags().BoolVar(
		&FlagVirtualEnvs,
		"virtualenvs",
		false,
		"Remove virtualenvs (rm -rf ~/.local/share/virtualenvs/*)",
	)
	Cmd.Flags().BoolVar(
		&FlagNotionCache,
		"notion-cache",
		false,
		"Remove Notion cache (rm -rf ~/Library/Application Support/Notion/Partitions/notion/Service Worker/CacheStorage)",
	)
}

func dirSize(path string) int64 {
	var size int64
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	return size
}

func humanSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
