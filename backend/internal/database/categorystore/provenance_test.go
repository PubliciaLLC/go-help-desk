package categorystore_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Deleting a category, a type or an item takes its field attachments with it and
// writes an audit entry for each in the same statement. That statement is not
// auditstore, so it takes the provenance from the context itself.
func TestAuditProvenance_CategoryNodeDeleteRecordsIt(t *testing.T) {
	key := uuid.New()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want audit.Provenance
	}{
		{"a key", audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: key}),
			audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: key}},
		{"a session", audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaWeb}), audit.Provenance{Via: audit.ViaWeb}},
		{"none", context.Background(), audit.Provenance{}},
	} {
		for _, node := range []string{"category", "type", "item"} {
			t.Run(tc.name+"/"+node, func(t *testing.T) {
				db, closeDB := testutil.NewDB(t)
				defer closeDB()
				q, tx, rollback := testutil.TxQueriesTx(t, db)
				defer rollback()
				s := categorystore.New(q)
				ctx := context.Background()

				cat := category.Category{ID: uuid.New(), Name: "Prov " + uuid.NewString(), Active: true}
				require.NoError(t, s.CreateCategory(ctx, cat))
				typ := category.Type{ID: uuid.New(), CategoryID: cat.ID, Name: "T", Active: true}
				require.NoError(t, s.CreateType(ctx, typ))
				item := category.Item{ID: uuid.New(), TypeID: typ.ID, Name: "I", Active: true}
				require.NoError(t, s.CreateItem(ctx, item))

				scope := map[string]uuid.UUID{"category": cat.ID, "type": typ.ID, "item": item.ID}[node]
				var def uuid.UUID
				require.NoError(t, tx.QueryRow(`INSERT INTO custom_field_defs (name, field_type) VALUES ($1, 'text') RETURNING id`, "F "+uuid.NewString()).Scan(&def))
				_, err := tx.Exec(`INSERT INTO custom_field_assignments (field_def_id, scope_type, scope_id) VALUES ($1, $2, $3)`, def, node, scope)
				require.NoError(t, err)

				switch node {
				case "category":
					require.NoError(t, s.DeleteCategory(tc.ctx, cat.ID, nil))
				case "type":
					require.NoError(t, s.DeleteType(tc.ctx, typ.ID, nil))
				default:
					require.NoError(t, s.DeleteItem(tc.ctx, item.ID, nil))
				}

				var via, kind sql.NullString
				var cid uuid.NullUUID
				require.NoError(t, tx.QueryRow(`SELECT via, credential_kind, credential_id FROM audit_log
					WHERE entity_type = 'custom_field' AND entity_id = $1 AND action = 'custom_field_detached'`, def).Scan(&via, &kind, &cid))
				require.Equal(t, tc.want.Via, via.String)
				require.Equal(t, via.Valid, tc.want.Via != "", "NULL, not an empty string, when there is none")
				require.Equal(t, tc.want.CredentialKind, kind.String)
				require.Equal(t, kind.Valid, tc.want.CredentialKind != "")
				require.Equal(t, tc.want.CredentialID, cid.UUID)
				require.Equal(t, cid.Valid, tc.want.CredentialID != uuid.Nil)
			})
		}
	}
}
