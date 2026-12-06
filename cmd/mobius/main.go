package main

import (
	"context"
	"fmt"
	"mobius/internal/cli"
	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/llm"
	"mobius/pkg/orchestrator"
	"mobius/pkg/roles"
	"mobius/pkg/tools"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

var Version = "v0.1.0"

func printUsage() {
	fmt.Printf(`mobius %s — High-Performance AI Agent Harness in Go

Usage:
  mobius [flags] [directory] [instruction]
  mobius [directory] migrate
  mobius [directory] runs view [run-id]
  mobius [directory] runs diff <run-id>
  mobius [directory] runs merge <run-id> [--continue]
  mobius [directory] runs continue <run-id> [--model <model>]
  mobius [directory] runs discard <run-id>
  mobius [directory] orchestration view <orchestration-id>
  mobius [directory] orchestration continue <orchestration-id>

Examples:
  mobius                              # Launch interactive TUI in current directory
  mobius ui                           # Launch Orchestrator Web/Desktop UI server
  mobius "fix test failures"          # Run one-shot instruction in current directory
  mobius ~/my-repo "add unit tests"   # Run instruction in target directory

Flags:
  -v, --version    Print mobius version
  -h, --help       Show this help message

Environment Variables:
  ANTHROPIC_API_KEY   Anthropic Claude API key
  OPENAI_API_KEY      OpenAI API key
  GEMINI_API_KEY      Google Gemini API key
  DEEPSEEK_API_KEY    DeepSeek API key
  OPENROUTER_API_KEY  OpenRouter API key
`, Version)
}

func main() {
	_ = godotenv.Load()

	if len(os.Args) > 1 && os.Args[1] == "ui" {
		runUIServer(os.Args[2:])
		return
	}

	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(argv []string) error {
	workDir, args := workDirFromArgs(argv)
	if len(args) == 1 {
		switch args[0] {
		case "-v", "--version":
			fmt.Printf("mobius %s\n", Version)
			return nil
		case "-h", "--help":
			printUsage()
			return nil
		}
	}
	var command runCommand
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	} else {
		var err error
		command, err = parseRunCommand(args)
		if err != nil {
			return err
		}
	}
	ctx := context.Background()
	switch command.name {
	case "migrate":
		return runstore.MigrateLegacy(ctx, os.Stdout, workDir)
	case "view":
		return runstore.View(ctx, os.Stdout, workDir, command.id)
	case "diff":
		return runstore.Diff(ctx, os.Stdout, workDir, command.id)
	case "merge":
		merge := runstore.Merge
		if command.option == "--continue" {
			merge = runstore.ContinueMerge
		}
		if err := merge(ctx, workDir, command.id); err != nil {
			return err
		}
		fmt.Printf("Run %s changes applied and staged. Review them, then commit when ready.\n", command.id)
		return nil
	case "discard":
		return runstore.Discard(ctx, workDir, command.id)
	case "orchestration-view":
		return runstore.ViewOrchestration(ctx, os.Stdout, workDir, command.id)
	}

	store, err := runstore.New(ctx, workDir)
	if err != nil {
		return err
	}
	defer store.Close()
	executionDir := workDir
	var saved runstore.Record
	var orchestration *runstore.Orchestration
	switch command.name {
	case "orchestration-continue":
		o, err := store.LookupOrchestration(ctx, command.id)
		if err != nil {
			return err
		}
		orchestration = &o
		if o.WorkerRunID != "" {
			saved, err = store.Lookup(ctx, o.WorkerRunID)
			if err != nil {
				return err
			}
			executionDir = saved.Workspace
		} else {
			executionDir = o.Workspace
		}
	case "continue":
		saved, err = store.Lookup(ctx, command.id)
		if err != nil {
			return err
		}
		executionDir = saved.Workspace
	}
	registry := tools.NewDefaultRegistry(executionDir)

	cfg, err := llm.LoadConfigWithFallback("")
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Auto-select provider based on available environment variables if default has no key
	cfg.AutoSelectModel()

	roleStore, err := roles.Open(context.Background(), "roles")
	if err != nil {
		return fmt.Errorf("load roles: %w", err)
	}

	if err := llm.LoadExtraModels(cfg, ""); err != nil {
		fmt.Printf("Error: extra models: %v\n", err)
	}
	if conns, active, err := llm.LoadSaved(""); err == nil {
		cfg.ImportConnections(conns, active)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("load saved API connections: %w", err)
	}

	modelName := cfg.ActiveModel
	if command.name == "continue" || (command.name == "orchestration-continue" && saved.Model != "") {
		modelName = saved.Model
		if command.option != "" {
			modelName = command.option
		}
	}
	provider, err := cfg.GetProviderForModel(modelName)
	if err != nil {
		return fmt.Errorf("load provider for %q: %w", modelName, err)
	}
	pCost, cCost := cfg.GetPrices(modelName)
	model := orchestrator.ModelSpec{
		Name:            modelName,
		Provider:        provider,
		PromptPrice:     pCost,
		CompletionPrice: cCost,
	}

	factory := func(reg *tools.Registry, m orchestrator.ModelSpec) (*agent.Agent, error) {
		return agent.NewAgentWithArtifacts(m.Provider, reg, m.Name, m.PromptPrice, m.CompletionPrice, store, store.ArtifactDir())
	}

	if command.name == "continue" || command.name == "orchestration-continue" {
		resumeCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
		ws, err := orchestrator.NewWorkspace(resumeCtx, "resume", roleStore, registry, model, factory)
		if err != nil {
			return err
		}
		defer ws.Close()
		if worker, ok := ws.Manager().WorkerFor(saved.TeamID, saved.RoleID); ok {
			worker.Session.Agent.SetLineHook(func(string) {})
		}
		var answer string
		if orchestration != nil {
			answer, err = ws.ContinueStoredOrchestration(resumeCtx, store, *orchestration)
		} else {
			answer, err = ws.ContinueStoredRun(resumeCtx, store, command.id, command.option != "")
		}
		if err == nil && answer != "" {
			fmt.Fprintln(os.Stdout, answer)
		}
		return err
	}
	app, err := cli.Boot(ctx, roleStore, registry, model, factory, store, cfg, workDir)
	if err != nil {
		return fmt.Errorf("open chats: %w", err)
	}
	app.TrackRuns = true
	defer app.Workspaces.Each(func(w *orchestrator.Workspace) { w.Close() })

	if len(args) > 0 {
		userInstruction := strings.Join(args, " ")
		active, err := app.Sessions.GetActive()
		if err != nil {
			return err
		}
		return cli.RunGoal(app, active, userInstruction)
	}
	cli.StartInteractive(app)
	return nil
}

// workDirFromArgs uses the first argument when it is a directory.
// Anything after that is a one-shot instruction. A non-directory first
// argument stays part of the instruction.
func workDirFromArgs(args []string) (string, []string) {
	if len(args) == 0 {
		return ".", args
	}
	info, err := os.Stat(args[0])
	if err != nil || !info.IsDir() {
		return ".", args
	}
	abs, err := filepath.Abs(args[0])
	if err != nil {
		return args[0], args[1:]
	}
	return abs, args[1:]
}

type runCommand struct{ name, id, option string }

func parseRunCommand(args []string) (runCommand, error) {
	if len(args) == 0 {
		return runCommand{}, nil
	}
	if len(args) == 1 && args[0] == "migrate" {
		return runCommand{name: "migrate"}, nil
	}
	if args[0] == "orchestration" {
		if len(args) == 3 && runstore.IsOrchestrationID(args[2]) {
			switch args[1] {
			case "view":
				return runCommand{name: "orchestration-view", id: args[2]}, nil
			case "continue":
				return runCommand{name: "orchestration-continue", id: args[2]}, nil
			}
		}
		return runCommand{}, fmt.Errorf("invalid orchestration command; see mobius --help")
	}
	if args[0] == "runs" {
		args = args[1:]
		if len(args) == 0 {
			return runCommand{name: "view"}, nil
		}
	} else if (args[0] != "view" || len(args) != 1) &&
		(len(args) < 2 || !runstore.IsRunID(args[1])) {
		return runCommand{}, nil
	} else {
		switch args[0] {
		case "view", "diff", "merge", "continue", "discard":
		default:
			return runCommand{}, nil
		}
	}
	cmd := runCommand{name: args[0]}
	if cmd.name == "list" {
		cmd.name = "view"
	}
	if cmd.name == "view" && len(args) == 1 {
		return cmd, nil
	}
	if len(args) >= 2 && runstore.IsRunID(args[1]) {
		cmd.id = args[1]
		switch cmd.name {
		case "view", "diff", "discard":
			if len(args) == 2 {
				return cmd, nil
			}
		case "merge":
			if len(args) == 2 || (len(args) == 3 && args[2] == "--continue") {
				if len(args) == 3 {
					cmd.option = args[2]
				}
				return cmd, nil
			}
		case "continue":
			if len(args) == 2 || (len(args) == 4 && args[2] == "--model" && args[3] != "") {
				if len(args) == 4 {
					cmd.option = args[3]
				}
				return cmd, nil
			}
		}
	}
	return runCommand{}, fmt.Errorf("invalid run command; see mobius --help")
}
