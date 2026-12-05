package workbench

import (
	"context"
	"os"
	"path/filepath"

	"mobius/internal/cli"
	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/llm"
	"mobius/pkg/orchestrator"
	"mobius/pkg/roles"
	"mobius/pkg/sensors"
	"mobius/pkg/tools"
)

// Booted bundles a workbench.Service with its Mobius runtime teardown hooks.
type Booted struct {
	Service      *Service
	RuntimeReady bool
	closeFn      func()
}

// Close cancels active agent runs and shuts down workspaces and event logs.
func (b *Booted) Close() {
	if b == nil {
		return
	}
	if b.Service != nil {
		b.Service.Close()
	}
	if b.closeFn != nil {
		b.closeFn()
	}
}

type bootedRuntime struct {
	rt    Runtime
	app   *cli.App
	store *runstore.Store
}

func (r *bootedRuntime) close() {
	if r == nil {
		return
	}
	if r.app != nil {
		r.app.Workspaces.Each(func(w *orchestrator.Workspace) { w.Close() })
	}
	if r.store != nil {
		_ = r.store.Close()
	}
}

func attachWorkspaceSensors(ag *agent.Agent, workDir string) {
	if ag == nil || workDir == "" {
		return
	}
	ag.SetSensors(sensors.LoadForDir(workDir))
}

func tryBootRuntime(ctx context.Context, workDir string, roleStore *roles.Store) *bootedRuntime {
	if roleStore == nil {
		return nil
	}
	store, err := runstore.New(ctx, workDir)
	if err != nil {
		return nil
	}
	cfg, err := llm.LoadConfigWithFallback("")
	if err != nil {
		_ = store.Close()
		return nil
	}
	cfg.AutoSelectModel()
	_ = llm.LoadExtraModels(cfg, "")
	if conns, active, cerr := llm.LoadSaved(""); cerr == nil {
		cfg.ImportConnections(conns, active)
	}
	provider, perr := cfg.GetProviderForModel("")
	if perr != nil {
		_ = store.Close()
		return nil
	}

	pCost, cCost := cfg.GetPrices(cfg.ActiveModel)
	model := orchestrator.ModelSpec{
		Name:            cfg.ActiveModel,
		Provider:        provider,
		PromptPrice:     pCost,
		CompletionPrice: cCost,
	}
	registry := tools.NewDefaultRegistry(workDir)
	factory := func(reg *tools.Registry, m orchestrator.ModelSpec) (*agent.Agent, error) {
		ag, aerr := agent.NewAgentWithArtifacts(m.Provider, reg, m.Name, m.PromptPrice, m.CompletionPrice, store, store.ArtifactDir())
		if aerr != nil {
			return nil, aerr
		}
		// Attach AGENTS.md Build/Test/Lint post-edit sensors directly to worker agents.
		attachWorkspaceSensors(ag, workDir)
		return ag, nil
	}
	booted, berr := cli.Boot(ctx, roleStore, registry, model, factory, store, cfg, workDir)
	if berr != nil {
		_ = store.Close()
		return nil
	}
	booted.TrackRuns = true
	return &bootedRuntime{
		rt:    cli.NewTUIBackend(booted),
		app:   booted,
		store: store,
	}
}

// OpenForWorkDir boots Mobius for workDir, attaching live orchestrator & worker
// teams when an LLM provider is configured, or falling back gracefully so the
// user can inspect roles and connect an API key right from the UI.
func OpenForWorkDir(ctx context.Context, workDir, version string) (*Booted, error) {
	if workDir == "" {
		if wd, err := os.Getwd(); err == nil {
			workDir = wd
		} else {
			workDir = "."
		}
	}
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}

	rolesDir := filepath.Join(workDir, "roles")
	if _, err := os.Stat(rolesDir); err != nil {
		rolesDir = "roles"
	}
	roleStore, _ := roles.Open(ctx, rolesDir)

	var rt Runtime
	var app *cli.App
	live := tryBootRuntime(ctx, workDir, roleStore)
	if live != nil {
		rt = live.rt
		app = live.app
	}

	svc := NewService(rt, app, roleStore, Options{
		WorkDir: workDir,
		DataDir: filepath.Join(workDir, ".mobius"),
		Version: version,
	})

	// Allow cold-start SaveConnection to hot-boot the live runtime with zero restart.
	svc.reinitFn = func(dir string) (Runtime, *cli.App, func()) {
		next := tryBootRuntime(context.Background(), dir, roleStore)
		if next == nil {
			return nil, nil, nil
		}
		return next.rt, next.app, next.close
	}

	return &Booted{
		Service:      svc,
		RuntimeReady: rt != nil,
		closeFn: func() {
			if live != nil {
				live.close()
			}
		},
	}, nil
}
