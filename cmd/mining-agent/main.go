package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"ai-access-gateway/internal/buildinfo"
	"ai-access-gateway/internal/database"
	"ai-access-gateway/internal/miningagent"
	"ai-access-gateway/internal/store"
)

type config struct {
	ListenAddress             string   `json:"listen_address"`
	MiningRoot                string   `json:"mining_root"`
	Token                     string   `json:"token"`
	LogFile                   string   `json:"log_file"`
	MinerLogFile              string   `json:"miner_log_file"`
	AllowedArchivePrefixes    []string `json:"allowed_archive_prefixes"`
	RequireFencedCommands     bool     `json:"require_fenced_commands"`
	CommandReceiptDirectory   string   `json:"command_receipt_directory"`
	RequireGPUStartPermit     bool     `json:"require_gpu_start_permit"`
	GPUStartPermitDatabaseURL string   `json:"gpu_start_permit_database_url"`
}

func main() {
	configPath := flag.String("config", "mining-agent.json", "path to the agent configuration file")
	version := flag.Bool("version-json", false, "print the running build and API contracts without starting services")
	flag.Parse()
	if *version {
		if err := buildinfo.Write(os.Stdout, buildinfo.MiningAgent); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(*configPath); err != nil {
		log.Fatal(err)
	}
}

func run(configPath string) error {
	settings, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	logFile, err := openLog(settings.LogFile)
	if err != nil {
		return err
	}
	defer logFile.Close()
	log.SetOutput(logFile)
	log.SetFlags(log.Ldate | log.Ltime | log.LUTC)

	createController := miningagent.NewController
	if settings.RequireFencedCommands {
		createController = miningagent.NewOwnedController
	}
	controller, err := createController(settings.MiningRoot, settings.MinerLogFile, settings.AllowedArchivePrefixes...)
	if err != nil {
		return err
	}
	if closer, ok := controller.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	agent, err := miningagent.NewServer(settings.Token, controller)
	if settings.RequireFencedCommands {
		agent, err = miningagent.NewFencedServer(settings.Token, controller)
	}
	if err != nil {
		return err
	}
	if settings.CommandReceiptDirectory != "" {
		if !settings.RequireFencedCommands {
			return errors.New("command receipts require fenced commands")
		}
		if err := agent.EnableDurableReceipts(settings.CommandReceiptDirectory); err != nil {
			return err
		}
		defer agent.CloseDurableReceipts()
	}
	if settings.RequireGPUStartPermit {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		db, err := database.Open(ctx, settings.GPUStartPermitDatabaseURL)
		if err != nil {
			return fmt.Errorf("GPU permit database unavailable: %w", err)
		}
		defer db.Close()
		var ready bool
		err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('gpu_executor_permits') AND conname='gpu_executor_permits_executor_check' AND pg_get_constraintdef(oid) LIKE '%vision_mining%') AND EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid=to_regclass('gpu_executor_permits') AND attname='vision_mining_command_sha256' AND NOT attisdropped)`).Scan(&ready)
		if err != nil || !ready {
			return errors.New("GPU permit schema unavailable")
		}
		if err := agent.EnableGPUStartPermits(store.New(db)); err != nil {
			return err
		}
	}
	server := &http.Server{
		Addr:              settings.ListenAddress,
		Handler:           agent.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      35 * time.Minute,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	log.Printf("mining agent listening on %s; root=%s", settings.ListenAddress, settings.MiningRoot)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func loadConfig(path string) (config, error) {
	file, err := os.Open(path)
	if err != nil {
		return config{}, fmt.Errorf("open config: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var settings config
	if err := decoder.Decode(&settings); err != nil {
		return config{}, fmt.Errorf("decode config: %w", err)
	}
	if settings.ListenAddress == "" {
		settings.ListenAddress = "0.0.0.0:8092"
	}
	if settings.MiningRoot == "" || len(settings.Token) < 32 {
		return config{}, errors.New("mining_root and a token of at least 32 characters are required")
	}
	if settings.RequireGPUStartPermit && (!settings.RequireFencedCommands || settings.GPUStartPermitDatabaseURL == "") {
		return config{}, errors.New("GPU start permits require fenced commands and a permit database URL")
	}
	if !settings.RequireGPUStartPermit && settings.GPUStartPermitDatabaseURL != "" {
		return config{}, errors.New("permit database URL requires GPU start permits")
	}
	base := filepath.Dir(path)
	if settings.LogFile == "" {
		settings.LogFile = filepath.Join(base, "mining-agent.log")
	}
	if settings.MinerLogFile == "" {
		settings.MinerLogFile = filepath.Join(base, "miner-output.log")
	}
	if len(settings.AllowedArchivePrefixes) == 0 {
		settings.AllowedArchivePrefixes = []string{"https://github.com/doktor83/SRBMiner-Multi/releases/download/"}
	}
	return settings, nil
}

func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
