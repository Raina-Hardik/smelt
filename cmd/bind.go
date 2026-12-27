package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// flagKeys maps a flag to the viper key every command reads it through, so
// flags, SMELT_* env vars and config.yaml always agree. A flag shared by several
// commands (--src, --workers, the transcode flags) has one key for all of them.
var flagKeys = map[string]string{
	"src":                   "transcode.src",
	"ext":                   "transcode.ext",
	"workers":               "smelt.workers",
	"codec":                 "transcode.codec",
	"crf":                   "transcode.crf",
	"preset":                "transcode.preset",
	"hwaccel":               "transcode.hwaccel",
	"hwdecode":              "transcode.hwdecode",
	"audio-codec":           "transcode.audio_codec",
	"audio-bitrate":         "transcode.audio_bitrate",
	"inplace":               "transcode.inplace",
	"skip-hardlinked":       "transcode.skip_hardlinked",
	"skip-source-codec":     "transcode.skip_source_codecs",
	"force":                 "transcode.force",
	"output-dir":            "transcode.output_dir",
	"suffix":                "transcode.suffix",
	"to":                    "transcode.to",
	"profile":               "transcode.profile",
	"ffmpeg-arg":            "transcode.ffmpeg_args",
	"subs":                  "transcode.subs",
	"audio-lang":            "transcode.audio_lang",
	"sub-lang":              "transcode.sub_lang",
	"max-height":            "transcode.max_height",
	"only-if-smaller":       "transcode.only_if_smaller",
	"decode-threads":        "transcode.decode_threads",
	"chunk-duration":        "transcode.chunk_duration",
	"chunk-cooldown":        "transcode.chunk_cooldown",
	"max-temp":              "transcode.max_temp",
	"i-know-this-drops-hdr": "transcode.allow_hdr_loss",
	"keep-dynamic-hdr":      "transcode.keep_dynamic_hdr",
	"dry-run":               "transcode.dry_run",
}

// commandFlagKeys gives a command's own flags keys in a section named after
// it, and wins over flagKeys.
var commandFlagKeys = map[string]map[string]string{
	"clean": {"dry-run": "clean.dry_run"},
	"each":  {"name": "each.name"},
	"history": {
		"limit":  "history.limit",
		"failed": "history.failed",
	},
	"next": {
		"worker": "next.worker",
		"limit":  "next.limit",
	},
	"serve": {
		"addr":          "serve.addr",
		"scripts-dir":   "serve.scripts_dir",
		"max-files":     "serve.max_files",
		"token-file":    "serve.token_file",
		"no-auth":       "serve.no_auth",
		"notify-on":     "serve.notify_on",
		"notify-format": "serve.notify_format",
	},
	"watch": {
		"interval": "watch.interval",
		"once":     "watch.once",
		"name":     "watch.name",
	},
	"workflow": {
		"out":      "workflow.out",
		"name":     "workflow.name",
		"schedule": "workflow.schedule",
		"rule":     "workflow.rules",
	},
}

// unboundCommands have flags that are not settings: match's flags are the
// conditions being tested, and config init's --force decides whether to
// overwrite the very file it would otherwise be read from.
var unboundCommands = map[string]bool{"match": true, "init": true}

// bound reports whether cmd's flags are settings read through viper. Cobra's
// own completion commands are not smelt's to configure.
func bound(cmd *cobra.Command) bool {
	if !cmd.HasParent() || unboundCommands[cmd.Name()] {
		return false // the root's own flags are bound by bindRootFlags
	}
	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == "completion" || c.Name() == cobra.ShellCompRequestCmd {
			return false
		}
	}
	return true
}

func flagKey(cmd *cobra.Command, flag string) (string, bool) {
	if key, ok := commandFlagKeys[cmd.Name()][flag]; ok {
		return key, true
	}
	key, ok := flagKeys[flag]
	return key, ok
}

// bindFlags binds the running command's flags to their viper keys. It runs at
// execution time rather than in init because commands share flag names: bound
// at init, whichever command registered last would own the key, and the same
// flag on another command would be silently ignored.
func bindFlags(cmd *cobra.Command, _ []string) error {
	if !bound(cmd) {
		return nil
	}
	var err error
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if err != nil || f.Name == "help" {
			return
		}
		key, ok := flagKey(cmd, f.Name)
		if !ok {
			err = fmt.Errorf("%s --%s has no viper key", cmd.CommandPath(), f.Name)
			return
		}
		err = viper.BindPFlag(key, f)
	})
	return err
}
