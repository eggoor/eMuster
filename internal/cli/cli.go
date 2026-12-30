package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/eggoor/eMuster/internal/config"
	"github.com/eggoor/eMuster/internal/paths"
)

const (
	exitOK         = 0
	exitError      = 1
	exitUsage      = 2
	exitNoProvider = 3
	exitAllLimited = 4
	exitFailed     = 5
	exitConflict   = 6
)

type globalOptions struct {
	JSON      bool
	ConfigDir string
	StateDir  string
	// helpOut receives a command's flag list when it is asked for help.
	helpOut io.Writer
}

type commandSpec struct {
	name    string
	summary string
	usage   string // synopsis for emuster help COMMAND
	about   string // optional longer description
	run     func(args []string, g globalOptions, d deps, stdin io.Reader, stdout, stderr io.Writer) int
}

func commandSpecs() []commandSpec {
	return []commandSpec{
		{name: "setup", summary: "Write the provider catalog and set up agent CLIs",
			usage: "emuster setup [--merge | --overwrite] [--dry-run] [--yes-all | --only IDS | --none] [--no-check]",
			about: "Writes the built-in provider catalog to your providers.json (asking whether to merge\n" +
				"into or overwrite an existing one), detects agent CLIs, offers to install missing\n" +
				"ones and to log in to the ones it installed. Ends by testing the providers that are\n" +
				"set up, like emuster check --deep.",
			run: runSetup},
		{name: "secret", summary: "Store, export, import, or set up API keys",
			usage: "emuster secret set NAME\n       emuster secret where NAME\n       emuster secret missing\n       emuster secret export [--all] [--force] [--dry-run] [--passphrase-file PATH] FILE [NAME...]\n       emuster secret import (--from-env | --dotenv PATH | --file PATH) [--dry-run] [--overwrite] [--passphrase-file PATH]\n       emuster secret wizard [--free-only] [--tier TIER] [--no-browser] [--only IDS]",
			about: "set reads the value without echo and stores it in the OS keychain (or eMuster's\n" +
				"secrets folder). where says where a secret was found, never its value. export\n" +
				"and import move named secrets as an encrypted bundle; wizard walks through\n" +
				"missing API keys one provider at a time.",
			run: runSecret},
		{name: "list", summary: "List providers with cost, data policy and availability",
			usage: "emuster list [--all]", run: runList},
		{name: "check", summary: "Check that providers are set up; --deep tests them",
			usage: "emuster check [--deep] [--verbose] [IDS...]",
			about: "Without --deep: agent programs are on PATH, API keys exist and the model is\n" +
				"listed. With --deep: API providers answer a one-line chat, and agents run a tiny\n" +
				"test job, paid ones too. Without IDS, that is every provider that is set up.",
			run: runCheck},
		{name: "run", summary: "Run a brief on an agent or API provider",
			usage: "emuster run (--auto | --provider IDS) --brief FILE [--repo DIR] [flags]",
			about: "Agent jobs (--repo) work on a copy of the repository; review with emuster diff and\n" +
				"apply with emuster take. Agent CLIs do them, and API providers that you name or that\n" +
				"list the code capability: eMuster sends the model the files it needs and makes its\n" +
				"edits. Without --repo, the answer is printed and saved with the job.\n" +
				"--by agent or --by api leaves out the other sort. Paid providers need --allow-paid;\n" +
				"--allow-training=false leaves out providers that train on your data. --auto spreads\n" +
				"parallel jobs over the providers. One that hits a limit is paused and the next tried.\n" +
				"An agent may run jobs from inside its own job: they go to API providers only, get no\n" +
				"more permissions than that job, and cannot start further jobs.",
			run: runRun},
		{name: "jobs", summary: "List jobs", usage: "emuster jobs",
			about: "The newest come first. Jobs that an agent started from inside its own job are\n" +
				"indented below that job.",
			run: runJobs},
		{name: "show", summary: "Show a job's details", usage: "emuster show JOB", run: runShow},
		{name: "diff", summary: "Show a job's changes", usage: "emuster diff JOB", run: runDiff},
		{name: "take", summary: "Apply a job's changes to the repository",
			usage: "emuster take JOB [--force]",
			about: "Refuses (exit 6) when a file changed in the repository since the job started;\n" +
				"--force overwrites.",
			run: runTake},
		{name: "clean", summary: "Remove finished jobs", usage: "emuster clean [JOB | --older-than DURATION]",
			about: "Without arguments removes only finished jobs and keeps running jobs and changes\n" +
				"not yet taken. JOB removes that job; --older-than removes every older job.",
			run: runClean},
		{name: "paths", summary: "Show where config and state live", usage: "emuster paths", run: runPaths},
		{name: "version", summary: "Print the version", usage: "emuster version", run: runVersion},
		{name: "help", summary: "Show this help, or a command's", usage: "emuster help [COMMAND]", run: runHelp},
	}
}

func commandMap() map[string]commandSpec {
	m := make(map[string]commandSpec)
	for _, c := range commandSpecs() {
		m[c.name] = c
	}
	return m
}

// Main runs the eMuster CLI.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	g, rest, err := parseLeadingGlobal(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprintln(stderr, "Run 'emuster help' for usage.")
		return exitUsage
	}
	if len(rest) == 0 {
		printUsage(stdout)
		if dirs, err := resolveDirs(g); err == nil && !config.Exists(dirs) {
			fmt.Fprintln(stderr)
			if ran, code := offerSetup(dirs, g, cliDeps, stdin, stderr); ran {
				return code
			}
		}
		return exitUsage
	}

	cmdName := rest[0]
	cmdArgs := rest[1:]
	if cmdName == "-h" || cmdName == "--help" {
		cmdName = "help"
	}

	cmd, ok := commandMap()[cmdName]
	if !ok {
		fmt.Fprintf(stderr, "unknown command: %s\n", cmdName)
		fmt.Fprintln(stderr, "Run 'emuster help' for usage.")
		return exitUsage
	}
	if cmdName != "help" && wantsHelp(cmdArgs) {
		printCommandHelp(stdout, cmd)
		return exitOK
	}
	return cmd.run(cmdArgs, g, cliDeps, stdin, stdout, stderr)
}

func parseLeadingGlobal(args []string) (globalOptions, []string, error) {
	var g globalOptions
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--json":
			g.JSON = true
			i++
		case a == "--config-dir":
			if i+1 >= len(args) {
				return g, nil, errors.New("--config-dir requires a value")
			}
			g.ConfigDir = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--config-dir="):
			g.ConfigDir = strings.TrimPrefix(a, "--config-dir=")
			i++
		case a == "--state-dir":
			if i+1 >= len(args) {
				return g, nil, errors.New("--state-dir requires a value")
			}
			g.StateDir = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--state-dir="):
			g.StateDir = strings.TrimPrefix(a, "--state-dir=")
			i++
		case a == "--":
			return g, args[i+1:], nil
		case strings.HasPrefix(a, "-") && a != "-h" && a != "--help":
			// allow unknown global-like flags to fall through only when they are actually command flags?
			// keep original behavior: unknown flag is error
			return g, nil, fmt.Errorf("unknown flag: %s", a)
		default:
			return g, args[i:], nil
		}
	}
	return g, nil, nil
}

func newFlagSet(name string, g *globalOptions) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() { printFlags(g.helpOut, fs) }
	fs.BoolVar(&g.JSON, "json", g.JSON, "JSON output")
	fs.StringVar(&g.ConfigDir, "config-dir", g.ConfigDir, "user config directory")
	fs.StringVar(&g.StateDir, "state-dir", g.StateDir, "state directory")
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	return nil
}

func resolveDirs(g globalOptions) (paths.Dirs, error) {
	home, _ := os.UserHomeDir()
	d, err := paths.Resolve(os.Getenv, runtime.GOOS, home, paths.Exists)
	if err != nil {
		// Salvage with overrides / env.
		d = paths.Dirs{}
		if h := paths.Getenv(os.Getenv, "HOST_CONFIG_DIR"); h != "" {
			d.HostConfig = h
		} else {
			pd := os.Getenv("ProgramData")
			if pd == "" {
				pd = `C:\ProgramData`
			}
			d.HostConfig = paths.DefaultHostConfig(runtime.GOOS, pd, paths.Exists)
		}
		if g.ConfigDir != "" {
			d.UserConfig = g.ConfigDir
		} else {
			if v := paths.Getenv(os.Getenv, "CONFIG_DIR"); v != "" {
				d.UserConfig = v
			}
		}
		if g.StateDir != "" {
			d.State = g.StateDir
		} else {
			if v := paths.Getenv(os.Getenv, "STATE_DIR"); v != "" {
				d.State = v
			}
		}
	}
	// Flag overrides take precedence.
	if g.ConfigDir != "" {
		d.UserConfig = g.ConfigDir
	}
	if g.StateDir != "" {
		d.State = g.StateDir
	}
	// Env host override always applies (Resolve already handles it).
	if h := paths.Getenv(os.Getenv, "HOST_CONFIG_DIR"); h != "" {
		d.HostConfig = h
	}
	if d.UserConfig == "" || d.State == "" || d.HostConfig == "" {
		return paths.Dirs{}, fmt.Errorf("cannot resolve directories")
	}
	return d, nil
}
