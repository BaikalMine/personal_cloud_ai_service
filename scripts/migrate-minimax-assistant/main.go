package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"ai-access-gateway/internal/database"
)

func main() {
	config := flag.String("config", "", "existing native worker configuration")
	flag.Parse()
	if err := migrate(*config); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Versioned assistant budget migration applied; saved model response can be recovered.")
}

func migrate(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var settings map[string]string
	if err := json.NewDecoder(io.LimitReader(f, 16385)).Decode(&settings); err != nil {
		return err
	}
	if settings["DATABASE_URL"] == "" {
		return fmt.Errorf("database configuration unavailable")
	}
	db, err := sql.Open("postgres", settings["DATABASE_URL"])
	if err != nil {
		return fmt.Errorf("database configuration invalid")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return database.Migrate(ctx, db)
}
