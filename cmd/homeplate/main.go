package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	_ "time/tzdata"

	"github.com/bitsandben/homeplate/internal/config"
	"github.com/bitsandben/homeplate/internal/web"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	defaultDataDir := filepath.Join(home, ".homeplate")

	dataDir := flag.String("data-dir", defaultDataDir, "data directory")
	port := flag.Int("port", 0, "HTTP port (overrides config)")
	debug := flag.Bool("debug", false, "enable debug logging")
	protect := flag.String("protect", "", "protection key")
	flag.Parse()

	cfg, err := config.Load(*dataDir)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if *port != 0 {
		cfg.Port = *port
	}
	if *debug {
		cfg.Debug = true
	}
	if *protect != "" {
		cfg.ProtectKey = *protect
	}

	srv := web.NewServer(cfg)
	addr := fmt.Sprintf(":%d", cfg.Port)
	log.Printf("Homeplate listening on %s", addr)
	if err := srv.ListenAndServe(addr); err != nil {
		log.Fatal(err)
	}
}
