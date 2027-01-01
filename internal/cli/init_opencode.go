package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// opencodePluginFile is the generated plugin: ~/.config/opencode/plugins/
// tokensaver.ts, which opencode discovers on startup.
func opencodePluginFile() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "opencode", "plugins", "tokensaver.ts"), nil
}

// opencodePlugin is the TypeScript shim, a thin delegate: every rewrite
// decision lives in the tokensaver binary, and the plugin only carries it.
// It covers both plugin generations: opencode 2.x reads setup() and its
// execute.before hook; 1.x (>= 1.18.29) calls server() and uses the returned
// tool.execute.before hook. Any failure — a missing binary, an error, a
// timeout — passes the command through unchanged.
const opencodePlugin = `// tokensaver: rewrite shell commands through tokensaver run.
// Installed by "tokensaver init --agent opencode". Remove it with
// "tokensaver init --agent opencode --uninstall".
import { execFile } from "node:child_process"

const BIN = %q

function rewrite(command) {
  return new Promise((resolve) => {
    execFile(BIN, ["rewrite", "--hook-agent=opencode", "--", command], { encoding: "utf8", timeout: 3000, windowsHide: true },
      (err, stdout) => {
        if (err) return resolve(null)
        const out = String(stdout ?? "").trim()
        resolve(out && out !== command ? out : null)
      })
  })
}

async function maybeRewrite(toolName, args) {
  const name = String(toolName ?? "").toLowerCase()
  if (name !== "bash" && name !== "shell") return
  if (!args || typeof args.command !== "string" || args.command === "") return
  const rewritten = await rewrite(args.command)
  if (rewritten) args.command = rewritten
}

export default {
  id: "tokensaver",
  async setup(ctx) {
    await ctx.tool.hook("execute.before", async (event) => {
      await maybeRewrite(event?.tool, event?.input)
    })
  },
  async server() {
    return {
      "tool.execute.before": async (input, output) => {
        await maybeRewrite(input?.tool, output?.args)
      },
    }
  },
}
`

// opencodeInit installs or removes the plugin shim. The file is only
// replaced or removed when it matches a known generated version.
func opencodeInit(uninstall, dryRun, yes bool) error {
	path, err := opencodePluginFile()
	if err != nil {
		return err
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	want := fmt.Sprintf(opencodePlugin, exe)
	legacy := fmt.Sprintf(strings.Replace(opencodePlugin, `"--hook-agent=opencode", `, "", 1), exe)
	existing, readErr := os.ReadFile(path)
	known := string(existing) == want || string(existing) == legacy
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	if uninstall {
		if os.IsNotExist(readErr) {
			fmt.Println("nothing to do:", path)
			return nil
		}
		if readErr != nil {
			return readErr
		}
		if !known {
			fmt.Println("not removed:", path, "(content was modified; remove it by hand)")
			return nil
		}
		if dryRun {
			fmt.Println("dry run: would remove", path)
			return nil
		}
		if !yes && stdinIsTerminal() {
			fmt.Printf("Remove the plugin in %s? [y/N] ", path)
			if !confirm() {
				return nil
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Println("removed", path)
		return nil
	}
	if readErr == nil && string(existing) == want {
		fmt.Println("nothing to do:", path)
		return nil
	}
	if readErr == nil && !known {
		return fmt.Errorf("%s exists and is not a tokensaver plugin; refusing to overwrite", path)
	}
	if dryRun {
		fmt.Printf("dry run for %s:\n%s\n", path, want)
		return nil
	}
	if !yes && stdinIsTerminal() {
		fmt.Printf("Install the tokensaver plugin in %s? [y/N] ", path)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(path, []byte(want)); err != nil {
		return err
	}
	fmt.Println("updated", path)
	fmt.Println("Note: the plugin rewrites commands for the bash and shell tools in opencode 2.x and")
	fmt.Println("      1.x >= 1.18.29. Restart opencode to load it.")
	return nil
}
