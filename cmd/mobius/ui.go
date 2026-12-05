package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"mobius/internal/uiserver"
	"mobius/pkg/workbench"
)

func runUIServer(args []string) {
	fs := flag.NewFlagSet("ui", flag.ExitOnError)
	port := fs.Int("port", 7777, "localhost port for Mobius Workbench UI server")
	staticDir := fs.String("static", "", "path to built React frontend dist directory")
	_ = fs.Parse(args)

	workDir := "."
	if fs.NArg() > 0 {
		if info, err := os.Stat(fs.Arg(0)); err == nil && info.IsDir() {
			workDir = fs.Arg(0)
		}
	}
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}

	booted, err := workbench.OpenForWorkDir(context.Background(), workDir, Version)
	if err != nil {
		fmt.Printf("Error: Failed to initialize Mobius workbench: %v\n", err)
		os.Exit(1)
	}
	defer booted.Close()

	distDir := *staticDir
	if distDir == "" {
		candidates := []string{
			filepath.Join(workDir, "desktop", "frontend", "dist"),
			filepath.Join("desktop", "frontend", "dist"),
		}
		for _, c := range candidates {
			if info, statErr := os.Stat(filepath.Join(c, "index.html")); statErr == nil && !info.IsDir() {
				distDir = c
				break
			}
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := uiserver.New(booted.Service, distDir)
	url, err := srv.ListenAndServe(ctx, *port)
	if err != nil {
		fmt.Printf("Error: Failed to start Mobius Workbench UI server: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Mobius Workbench UI listening on %s\n", url)
	if !booted.RuntimeReady {
		fmt.Println("Note: No LLM API key detected in environment — set ANTHROPIC_API_KEY, OPENAI_API_KEY, or GEMINI_API_KEY (or use Models & APIs) to dispatch live agents.")
	}
	fmt.Println("Press Ctrl+C to stop.")
	<-ctx.Done()
}
