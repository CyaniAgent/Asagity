package worker

import (
	"flag"
	"log"

	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/config"
	"github.com/CyaniAgent/Asagity/core/src/Verse.Engine/internal/platform/mode"
)

// Run starts the background worker. Queue-heavy jobs only exist in production
// (Asynq/Valkey); in lite mode background work runs in-process inside the
// engine, so the worker simply reports the mode.
func Run() error {
	var modeFlag string
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.StringVar(&modeFlag, mode.FlagName, "", "runtime mode: lite|dev|production")
	_ = fs.Parse([]string{})

	cfg, _ := config.Load()
	md := mode.Resolve(modeFlag, cfg.Mode)

	switch md {
	case mode.Lite:
		log.Println("[worker] mode=lite: background jobs run in-process inside verse-engine.")
	default:
		log.Printf("[worker] mode=%s: Asynq worker wiring is not implemented yet (pending Phase 4).", md)
	}
	return nil
}
