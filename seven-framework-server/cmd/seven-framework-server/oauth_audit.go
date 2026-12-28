package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	external "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/infrastructure"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"io"
	"time"
)

func runOAuthAudit(args []string, out, stderr io.Writer) int {
	fs := flag.NewFlagSet("oauth-audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("config-dir", "", "service configuration directory")
	action := fs.String("action", "report", "report, quarantine or rollback")
	var f external.GrantFinding
	fs.Int64Var(&f.ID, "id", 0, "reviewed token ID")
	fs.IntVar(&f.Version, "version", -1, "current row version")
	fs.StringVar(&f.Reason, "reason", "", "reason from report")
	marker := fs.String("marker", "", "marker from quarantine")
	if fs.Parse(args) != nil || *dir == "" || fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	switch *action {
	case "report":
	case "quarantine", "rollback":
		if f.ID <= 0 || f.Version < 0 || (*action == "rollback" && *marker == "") || (*action == "quarantine" && f.Reason == "") {
			fs.Usage()
			return 2
		}
	default:
		fs.Usage()
		return 2
	}
	cfg, err := config.Load(*dir)
	if err != nil {
		fmt.Fprintln(stderr, "configuration unavailable")
		return 1
	}
	db, err := datasource.NewProvider(cfg.Datasource, nil)
	if err != nil {
		fmt.Fprintln(stderr, "database unavailable")
		return 1
	}
	defer db.Close()
	repo, err := external.NewRepository(db)
	if err != nil {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	enc := json.NewEncoder(out)
	if *action == "report" {
		rows, err := repo.AuditGrants(ctx)
		if err != nil || enc.Encode(rows) != nil {
			fmt.Fprintln(stderr, "audit failed")
			return 1
		}
		return 0
	}
	if *action == "quarantine" {
		*marker = rand.Text()
	}
	record := map[string]any{"action": *action, "finding": f, "marker": *marker, "nextVersion": f.Version + 1, "time": time.Now().UTC(), "committed": false}
	if enc.Encode(record) != nil {
		return 1
	}
	if err := repo.ChangeGrantAudit(ctx, f, *marker, *action == "rollback"); err != nil {
		fmt.Fprintln(stderr, "change refused, check version and audit marker")
		return 1
	}
	record["committed"] = true
	if enc.Encode(record) != nil {
		return 1
	}
	return 0
}
