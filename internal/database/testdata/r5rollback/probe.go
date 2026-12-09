package main

import (
	"ai-access-gateway/internal/database"
	"context"
	"fmt"
	"os"
	"time"
)

// Only the read-only compatibility gate; it does not bootstrap the admin,
// run migrations, start workers, connect to agents, or serve requests.
func rollbackSchemaCheck() int {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "rollback database not configured")
		return 2
	}
	db, err := database.OpenRuntime(ctx, dsn)
	if err == nil {
		defer db.Close()
		err = database.RequireR5BridgeSchema(ctx, db)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rollback bridge: runtime fence, database connection, or exact schema check failed")
		return 1
	}
	fmt.Println(`{"ready":true,"schema":107}`)
	return 0
}
