package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/dusansimic/bigbang-cli/internal/skillfiles"
)

func newSkillCommand(opts *GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Manage the Claude Code skill",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newSkillInstallCommand(opts))
	return cmd
}

func newSkillInstallCommand(opts *GlobalOptions) *cobra.Command {
	var dir string
	var force bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Write the skill for use without the plugin",
		Long: `Write the embedded SKILL.md to <dir>/SKILL.md. The default directory is
~/.claude/skills/bigbang. The skill is then available as /bigbang. It uses the
bigbang CLI through the Bash tool. Use the plugin instead to get the MCP tools.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := installSkill(dir, force)
			if err != nil {
				return err
			}
			if opts.Format == FormatText {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
				return err
			}
			return writeJSON(cmd.OutOrStdout(), map[string]string{"path": path})
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "target directory (default ~/.claude/skills/bigbang)")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite an existing SKILL.md")
	return cmd
}

// installSkill writes the standalone SKILL.md and returns its path.
func installSkill(dir string, force bool) (string, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", invalidInput("cannot find the home directory: %v (use --dir)", err)
		}
		dir = filepath.Join(home, ".claude", "skills", "bigbang")
	}
	doc, err := skillfiles.Standalone()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "SKILL.md")
	if _, err := os.Stat(path); err == nil && !force {
		return "", invalidInput("%s already exists: use --force to overwrite it", path)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", invalidInput("%v", err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", invalidInput("%v", err)
	}
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil { //nolint:gosec // a skill file is not secret
		return "", invalidInput("%v", err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path, nil //nolint:nilerr // the relative path is still correct
	}
	return abs, nil
}
