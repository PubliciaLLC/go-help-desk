package auditstore

import (
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// Every audit read copies its row into a dbgen.AuditLog through a converter in
// page_rows.go. A column added to dbgen.AuditLog, or to a query, must reach the
// Entry: a converter that skips one drops it without a compile error. This test
// fills every column of each row type with a value of its own and requires the
// converter to copy all of them.
func TestPageRows_CopyEveryStoredColumn(t *testing.T) {
	cases := []struct {
		name    string
		row     any
		convert func(any) dbgen.AuditLog
	}{
		{"SearchAuditLogRow", dbgen.SearchAuditLogRow{}, func(r any) dbgen.AuditLog { return searchLog(r.(dbgen.SearchAuditLogRow)) }},
		{"SearchAuditLogTextRow", dbgen.SearchAuditLogTextRow{}, func(r any) dbgen.AuditLog { return searchTextLog(r.(dbgen.SearchAuditLogTextRow)) }},
		{"ListAuditByEntityRow", dbgen.ListAuditByEntityRow{}, func(r any) dbgen.AuditLog { return entityLog(r.(dbgen.ListAuditByEntityRow)) }},
		{"ListAuditByEntityActionsRow", dbgen.ListAuditByEntityActionsRow{}, func(r any) dbgen.AuditLog { return feedLog(r.(dbgen.ListAuditByEntityActionsRow)) }},
	}
	logType := reflect.TypeOf(dbgen.AuditLog{})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := reflect.New(reflect.TypeOf(c.row)).Elem()
			for i := 0; i < row.NumField(); i++ {
				row.Field(i).Set(filled(row.Field(i).Type()))
			}
			want := reflect.New(logType).Elem()
			for i := 0; i < logType.NumField(); i++ {
				f := logType.Field(i)
				src := row.FieldByName(f.Name)
				require.True(t, src.IsValid(), "%s has no column %s", c.name, f.Name)
				require.Equal(t, f.Type, src.Type(), "%s.%s has another type", c.name, f.Name)
				want.Field(i).Set(src)
			}
			got := reflect.ValueOf(c.convert(row.Interface()))
			for i := 0; i < logType.NumField(); i++ {
				require.True(t, reflect.DeepEqual(want.Field(i).Interface(), got.Field(i).Interface()),
					"%s drops the column %s", c.name, logType.Field(i).Name)
			}
		})
	}
}

// filled is a non-zero value of type t, distinct enough that a dropped field
// cannot compare equal to its zero value.
func filled(t reflect.Type) reflect.Value {
	switch t {
	case reflect.TypeOf(uuid.UUID{}):
		return reflect.ValueOf(uuid.New())
	case reflect.TypeOf(uuid.NullUUID{}):
		return reflect.ValueOf(uuid.NullUUID{UUID: uuid.New(), Valid: true})
	case reflect.TypeOf(sql.NullString{}):
		return reflect.ValueOf(sql.NullString{String: "v", Valid: true})
	case reflect.TypeOf(pqtype.NullRawMessage{}):
		return reflect.ValueOf(pqtype.NullRawMessage{RawMessage: json.RawMessage(`{"k":"v"}`), Valid: true})
	case reflect.TypeOf(time.Time{}):
		return reflect.ValueOf(time.Unix(1700000000, 0).UTC())
	case reflect.TypeOf(json.RawMessage{}):
		return reflect.ValueOf(json.RawMessage(`{"k":"v"}`))
	}
	switch t.Kind() {
	case reflect.String:
		return reflect.ValueOf("v").Convert(t)
	case reflect.Bool:
		return reflect.ValueOf(true).Convert(t)
	}
	panic("no filler for " + t.String())
}
