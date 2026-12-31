package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// samlSigningOff turns signed SAML requests off, for an identity provider that
// cannot accept them. The app only ever turns them on. Like unlock, it needs
// shell access to the server, and the change and its audit entry are one
// transaction.
func samlSigningOff(ctx context.Context, out io.Writer) error {
	ctx = audit.WithProvenance(ctx, audit.Provenance{Via: audit.ViaCLI})
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	pool, err := database.New(ctx, cfg.DatabaseURL, "go-help-desk-cli")
	if err != nil {
		return fmt.Errorf("connecting to the database: %w", err)
	}
	defer pool.Close()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	err = database.InTx(ctx, sqlDB, dbgen.New(sqlDB), func(q *dbgen.Queries) error {
		if err := q.SetSetting(ctx, dbgen.SetSettingParams{Key: admin.KeySAMLSignRequests, Value: []byte("false")}); err != nil {
			return fmt.Errorf("writing the setting: %w", err)
		}
		// The administrator's word goes too: signing turned on again starts over.
		if err := q.SetSetting(ctx, dbgen.SetSettingParams{Key: admin.KeySAMLSignedRequired, Value: []byte(`""`)}); err != nil {
			return fmt.Errorf("withdrawing the confirmation: %w", err)
		}
		return auditstore.New(q).Create(ctx, audit.Entry{
			ID: uuid.New(), EntityType: "setting",
			// The id the server derives for a setting (settingEntityID).
			EntityID:  uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:"+admin.KeySAMLSignRequests)),
			Action:    "saml_signing_off",
			After:     map[string]any{"actor": "server console", "source": "cli"},
			CreatedAt: time.Now(),
		})
	})
	if err != nil {
		return err
	}
	fmt.Fprint(out, "SAML sign-in requests are no longer signed. Restart the server for this to take effect.\n"+
		"Until signing is on again, nobody can confirm who they are through SAML.\n")
	return nil
}
