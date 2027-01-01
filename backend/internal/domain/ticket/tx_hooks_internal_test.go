package ticket

import (
	"reflect"
	"testing"
)

// TestEveryHookSaysWhetherItRunsInsideATransaction makes a new hook a decision.
// One called inside InTx holds a database connection while it runs, so it must
// be wired on connections of its own (server.wireTicketLookups), and given a case
// in cmd/server's TestTicketTransactions_NeverWaitForTheirOwnPool. Wired on the
// main pool, enough of them at once freeze the server.
func TestEveryHookSaysWhetherItRunsInsideATransaction(t *testing.T) {
	inTx := map[string]bool{
		"Service.closedReopenPolicy": true,
		"Service.slaEnabled":         true, // wired in cmd/server
		"Service.userEmail":          true,
		"Service.copyLevels":         false,
		"Service.copyValues":         false, // after the commit
		"Service.resolveGate":        false, // before the transaction
		"CCDeps.Limits":              true,
		"CCDeps.Hourly":              true,
		"CCDeps.Daily":               true,
		"CCDeps.Staff":               true,
		"CCDeps.GuestDay":            true,
		"CCDeps.LookupHolder":        true,
		"CCDeps.EmailOnlyOK":         true,
		"CCDeps.OutsideScope":        true,
		"CCDeps.AllowedDomains":      true,
		"CCDeps.SenderAddress":       true,
		// The stores and collaborators NewService takes. Inside InTx use the
		// stores InTx passes, never these.
		"Service.store":      false,
		"Service.statuses":   false,
		"Service.dispatcher": false,
		"Service.auditStore": false,
		"Service.atomic":     false,
		"Service.sla":        false,
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(Service{}), reflect.TypeOf(CCDeps{})} {
		for i := range typ.NumField() {
			f := typ.Field(i)
			if f.Type.Kind() != reflect.Func && f.Type.Kind() != reflect.Interface {
				continue
			}
			if _, known := inTx[typ.Name()+"."+f.Name]; !known {
				t.Errorf("%s.%s is new: read this test's comment, then list it", typ.Name(), f.Name)
			}
		}
	}
}
