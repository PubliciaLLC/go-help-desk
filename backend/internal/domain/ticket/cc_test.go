package ticket_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

const (
	ccSender    = "helpdesk@help.example"
	ccRequester = "pat@customer.example"
	ccAddress   = "boss@customer.example"
)

// ccAccount is an account holding an address, in the state the case needs.
func ccAccount(role user.Role, mut ...func(*user.User)) *user.User {
	u := user.User{ID: uuid.New(), Email: ccAddress, Role: role}
	for _, m := range mut {
		m(&u)
	}
	return &u
}

func ccDeleted(u *user.User)  { t := time.Now(); u.DeletedAt = &t }
func ccDisabled(u *user.User) { u.Disabled = true }
func ccService(u *user.User)  { u.ServiceAccount = true }
func ccInput(addr string, holder *user.User) ticket.CCAddInput {
	return ticket.CCAddInput{
		Address:        addr,
		Holder:         holder,
		RequesterEmail: ccRequester,
		SenderAddress:  ccSender,
		EmailOnlyOK:    true,
	}
}

func TestCCEligibility_Table(t *testing.T) {
	staffHolder := ccAccount(user.RoleStaff)
	adminHolder := ccAccount(user.RoleAdmin)
	userHolder := ccAccount(user.RoleUser)
	withOptOut := func(in ticket.CCAddInput) ticket.CCAddInput { in.OptedOut = true; return in }
	staffSide := func(in ticket.CCAddInput) ticket.CCAddInput { in.StaffSide = true; return in }
	noEmailOnly := func(in ticket.CCAddInput) ticket.CCAddInput { in.EmailOnlyOK = false; return in }

	cases := []struct {
		name       string
		in         ticket.CCAddInput
		wantRefuse ticket.CCRefusal
		wantEmail  string
		wantLinked bool
		wantClear  bool
	}{
		{
			name:      "email-only address is normalised",
			in:        ccInput("  Boss@Customer.Example ", nil),
			wantEmail: ccAddress,
		},
		{
			name:       "malformed address is invalid",
			in:         ccInput("not-an-address", nil),
			wantRefuse: ticket.CCRefusedInvalid,
		},
		{
			name:       "display name is invalid",
			in:         ccInput("Boss <boss@customer.example>", nil),
			wantRefuse: ticket.CCRefusedInvalid,
		},
		{
			name:       "retired .invalid address is invalid",
			in:         ccInput("deleted-7@invalid", nil),
			wantRefuse: ticket.CCRefusedInvalid,
		},
		{
			name:       "address longer than 254 octets is invalid",
			in:         ccInput(strings.Repeat("a", 250)+"@x.io", nil),
			wantRefuse: ticket.CCRefusedInvalid,
		},
		{
			name:       "the help desk sender address is invalid",
			in:         ccInput("Helpdesk@Help.Example", nil),
			wantRefuse: ticket.CCRefusedInvalid,
		},
		{
			name:       "the requester's own address is refused",
			in:         ccInput("PAT@customer.example", nil),
			wantRefuse: ticket.CCRefusedIsRequester,
		},
		{
			name:       "the requester's own address is refused for staff too",
			in:         staffSide(ccInput(ccRequester, nil)),
			wantRefuse: ticket.CCRefusedIsRequester,
		},
		{
			name:       "live service account is refused on the requester side",
			in:         ccInput(ccAddress, ccAccount(user.RoleUser, ccService)),
			wantRefuse: ticket.CCRefusedService,
		},
		{
			name:       "live service account is refused for staff",
			in:         staffSide(ccInput(ccAddress, ccAccount(user.RoleStaff, ccService))),
			wantRefuse: ticket.CCRefusedService,
		},
		{
			name:       "deleted service account is still refused",
			in:         ccInput(ccAddress, ccAccount(user.RoleUser, ccService, ccDeleted)),
			wantRefuse: ticket.CCRefusedService,
		},
		{
			name:       "requester re-add of an opted-out address is refused",
			in:         withOptOut(ccInput(ccAddress, nil)),
			wantRefuse: ticket.CCRefusedOptedOut,
		},
		{
			name:       "requester re-add of an opted-out linked account is refused",
			in:         withOptOut(ccInput(ccAddress, userHolder)),
			wantRefuse: ticket.CCRefusedOptedOut,
		},
		{
			name:      "staff re-add of an opted-out address clears the opt-out",
			in:        staffSide(withOptOut(ccInput(ccAddress, nil))),
			wantEmail: ccAddress,
			wantClear: true,
		},
		{
			name:       "a live user account is linked",
			in:         ccInput(ccAddress, userHolder),
			wantEmail:  ccAddress,
			wantLinked: true,
		},
		{
			name:       "a live user account is linked even with guests off",
			in:         noEmailOnly(ccInput(ccAddress, userHolder)),
			wantEmail:  ccAddress,
			wantLinked: true,
		},
		{
			name:       "a live staff account is linked (N1)",
			in:         ccInput(ccAddress, staffHolder),
			wantEmail:  ccAddress,
			wantLinked: true,
		},
		{
			name:       "a live admin account is linked for staff too (N1)",
			in:         staffSide(ccInput(ccAddress, adminHolder)),
			wantEmail:  ccAddress,
			wantLinked: true,
		},
		{
			name:       "a disabled account is linked; it is inert at use, not at add",
			in:         ccInput(ccAddress, ccAccount(user.RoleUser, ccDisabled)),
			wantEmail:  ccAddress,
			wantLinked: true,
		},
		{
			name:      "a deleted account's address becomes email-only (O2)",
			in:        ccInput(ccAddress, ccAccount(user.RoleUser, ccDeleted)),
			wantEmail: ccAddress,
		},
		{
			name:       "a deleted account's address with guests off is no account",
			in:         noEmailOnly(ccInput(ccAddress, ccAccount(user.RoleUser, ccDeleted))),
			wantRefuse: ticket.CCRefusedNoAccount,
		},
		{
			name:       "an unknown address with guests off is no account",
			in:         staffSide(noEmailOnly(ccInput(ccAddress, nil))),
			wantRefuse: ticket.CCRefusedNoAccount,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ticket.CheckCCAdd(tc.in)
			if got.Refusal != tc.wantRefuse {
				t.Fatalf("refusal = %v, want %v", got.Refusal, tc.wantRefuse)
			}
			if got.Email != tc.wantEmail {
				t.Errorf("email = %q, want %q", got.Email, tc.wantEmail)
			}
			if (got.UserID != nil) != tc.wantLinked {
				t.Errorf("linked = %v, want %v", got.UserID != nil, tc.wantLinked)
			}
			if tc.wantLinked && got.UserID != nil && *got.UserID != tc.in.Holder.ID {
				t.Errorf("linked to %v, want the holder %v", *got.UserID, tc.in.Holder.ID)
			}
			if got.ClearOptOut != tc.wantClear {
				t.Errorf("ClearOptOut = %v, want %v", got.ClearOptOut, tc.wantClear)
			}
		})
	}
}

func TestEffectiveCCAccess_Matrix(t *testing.T) {
	requesterAdded := func(linked bool, canReply bool) ticket.CCRow {
		return ticket.CCRow{Linked: linked, AddedBy: ticket.AddedByRequester, CanReply: canReply}
	}
	staffAdded := func(linked bool, canReply bool) ticket.CCRow {
		return ticket.CCRow{Linked: linked, AddedBy: ticket.AddedByStaff, CanReply: canReply, StaffGrant: true}
	}
	// Linked rows are stored with can_reply true, whatever the box said.
	cases := []struct {
		name   string
		row    ticket.CCRow
		acting viewer.Kind
		want   ticket.CCTier
	}{
		// Adder: requester. No staff grant, so the role rule never applies.
		{"requester adds a user account", requesterAdded(true, true), viewer.Requester, ticket.CCReply},
		{"requester adds a staff account", requesterAdded(true, true), viewer.Staff, ticket.CCReply},
		{"requester adds a guest", requesterAdded(false, true), viewer.Guest, ticket.CCReply},
		// Adder: staff, "Can reply" unticked.
		{"staff unticked, user account", staffAdded(true, true), viewer.Requester, ticket.CCReply},
		{"staff unticked, staff account", staffAdded(true, true), viewer.Staff, ticket.CCReplyNotes},
		{"staff unticked, admin account", staffAdded(true, true), viewer.Admin, ticket.CCReplyNotes},
		{"staff unticked, guest", staffAdded(false, false), viewer.Guest, ticket.CCRead},
		// Adder: staff, "Can reply" ticked.
		{"staff ticked, user account", staffAdded(true, true), viewer.Requester, ticket.CCReply},
		{"staff ticked, staff account", staffAdded(true, true), viewer.Staff, ticket.CCReplyNotes},
		{"staff ticked, guest", staffAdded(false, true), viewer.Guest, ticket.CCReply},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ticket.EffectiveCCAccess(tc.row, tc.acting); got != tc.want {
				t.Fatalf("EffectiveCCAccess = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEffectiveCCAccess_ConversionChangesNothing(t *testing.T) {
	for _, canReply := range []bool{true, false} {
		for _, grant := range []bool{true, false} {
			if !canReply && !grant {
				continue // not a storable row: only staff can make a read-only CC
			}
			for _, addedBy := range []ticket.CCAddedBy{ticket.AddedByRequester, ticket.AddedByStaff} {
				if addedBy == ticket.AddedByStaff && !grant {
					continue // a staff-added row is a staff grant
				}
				before := ticket.CCRow{AddedBy: addedBy, CanReply: canReply, StaffGrant: grant}
				after := before
				after.Linked = true // conversion sets user_id and nothing else (T2)

				// The acting kind is the viewer's: a guest before, a user after.
				pre := ticket.EffectiveCCAccess(before, viewer.Guest)
				post := ticket.EffectiveCCAccess(after, viewer.Requester)
				if pre != post {
					t.Errorf("added by %s, can_reply %v, grant %v: tier %v before conversion, %v after",
						addedBy, canReply, grant, pre, post)
				}
			}
		}
	}
}

func TestEffectiveCCAccess_ActingKindNotStoredRole(t *testing.T) {
	staffLinked := ticket.CCRow{Linked: true, AddedBy: ticket.AddedByStaff, CanReply: true, StaffGrant: true}
	cases := []struct {
		name   string
		row    ticket.CCRow
		acting viewer.Kind
		want   ticket.CCTier
	}{
		// A staff account out of scope is the CC persona: the acting kind is
		// Requester, so the stored role (staff) grants nothing (P3).
		{"staff account acting as requester", staffLinked, viewer.Requester, ticket.CCReply},
		{"staff account acting as a guest", staffLinked, viewer.Guest, ticket.CCReply},
		{"staff account acting as staff", staffLinked, viewer.Staff, ticket.CCReplyNotes},
		{"admin account acting as admin", staffLinked, viewer.Admin, ticket.CCReplyNotes},
		// An email-only row is not linked to anyone, so no acting kind earns notes.
		{"email-only row, staff acting", ticket.CCRow{AddedBy: ticket.AddedByStaff, CanReply: true, StaffGrant: true}, viewer.Staff, ticket.CCReply},
		// A row without a staff grant never gives notes.
		{"requester row, staff acting", ticket.CCRow{Linked: true, AddedBy: ticket.AddedByRequester, CanReply: true}, viewer.Staff, ticket.CCReply},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ticket.EffectiveCCAccess(tc.row, tc.acting); got != tc.want {
				t.Fatalf("EffectiveCCAccess = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCCMayRemove_Table(t *testing.T) {
	requesterAdded := ticket.CCRow{AddedBy: ticket.AddedByRequester, CanReply: true}
	staffAdded := ticket.CCRow{AddedBy: ticket.AddedByStaff, CanReply: true, StaffGrant: true}
	cases := []struct {
		name string
		by   ticket.CCRemover
		row  ticket.CCRow
		self bool
		want bool
	}{
		{"staff removes a requester row", ticket.RemoveByStaff, requesterAdded, false, true},
		{"staff removes a staff row", ticket.RemoveByStaff, staffAdded, false, true},
		{"requester removes a row it added", ticket.RemoveByRequester, requesterAdded, false, true},
		{"requester cannot remove a staff row", ticket.RemoveByRequester, staffAdded, false, false},
		{"copy removes itself", ticket.RemoveByCopy, requesterAdded, true, true},
		{"copy removes itself from a staff row", ticket.RemoveByCopy, staffAdded, true, true},
		{"copy cannot remove another row", ticket.RemoveByCopy, requesterAdded, false, false},
		{"copy cannot remove another staff row", ticket.RemoveByCopy, staffAdded, false, false},
		{"the zero remover removes nothing", 0, requesterAdded, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ticket.CCMayRemove(tc.by, tc.row, tc.self); got != tc.want {
				t.Fatalf("CCMayRemove = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCCMailSet_Table(t *testing.T) {
	const (
		staffA = "agent@help.example"
		reqA   = "pat@customer.example"
		copyA  = "boss@customer.example"
		copyB  = "cc2@customer.example"
	)
	public := ticket.MailChange{NotifyCustomer: true}
	all := []ticket.MailTarget{
		{Address: copyA, To: ticket.MailCopy},
		{Address: reqA, To: ticket.MailRequester},
		{Address: staffA, To: ticket.MailStaff},
		{Address: copyB, To: ticket.MailCopy},
	}
	cases := []struct {
		name    string
		change  ticket.MailChange
		targets []ticket.MailTarget
		want    []ticket.MailTarget
	}{
		{
			name:    "public reply mails everyone, staff first",
			change:  public,
			targets: all,
			want: []ticket.MailTarget{
				{Address: staffA, To: ticket.MailStaff},
				{Address: reqA, To: ticket.MailRequester},
				{Address: copyA, To: ticket.MailCopy},
				{Address: copyB, To: ticket.MailCopy},
			},
		},
		{
			name:    "an address on two lists is mailed once, as the higher one",
			change:  public,
			targets: []ticket.MailTarget{{Address: copyA, To: ticket.MailCopy}, {Address: strings.ToUpper(copyA), To: ticket.MailStaff}},
			want:    []ticket.MailTarget{{Address: strings.ToUpper(copyA), To: ticket.MailStaff}},
		},
		{
			name:    "staff beats the requester, the requester beats a copy",
			change:  public,
			targets: []ticket.MailTarget{{Address: copyA, To: ticket.MailCopy}, {Address: copyA, To: ticket.MailRequester}},
			want:    []ticket.MailTarget{{Address: copyA, To: ticket.MailRequester}},
		},
		{
			name:    "the writer is not mailed",
			change:  ticket.MailChange{NotifyCustomer: true, WriterAddress: copyA},
			targets: all,
			want: []ticket.MailTarget{
				{Address: staffA, To: ticket.MailStaff},
				{Address: reqA, To: ticket.MailRequester},
				{Address: copyB, To: ticket.MailCopy},
			},
		},
		{
			name:    "an internal note mails no copy",
			change:  ticket.MailChange{Internal: true, NotifyCustomer: true},
			targets: all,
			want: []ticket.MailTarget{
				{Address: staffA, To: ticket.MailStaff},
				{Address: reqA, To: ticket.MailRequester},
			},
		},
		{
			name:    "a reply with notify_customer off mails no copy (S17)",
			change:  ticket.MailChange{NotifyCustomer: false},
			targets: all,
			want: []ticket.MailTarget{
				{Address: staffA, To: ticket.MailStaff},
				{Address: reqA, To: ticket.MailRequester},
			},
		},
		{
			name:    "nothing to mail gives nothing",
			change:  public,
			targets: nil,
			want:    nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ticket.CCMailSet(tc.change, tc.targets)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("CCMailSet = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCCTier_String(t *testing.T) {
	cases := []struct {
		tier ticket.CCTier
		want string
	}{
		{ticket.CCRead, "read"},
		{ticket.CCReply, "reply"},
		{ticket.CCReplyNotes, "reply_notes"},
		{ticket.CCTier(9), "CCTier(9)"},
	}
	for _, tc := range cases {
		if got := tc.tier.String(); got != tc.want {
			t.Errorf("CCTier(%d).String() = %q, want %q", int(tc.tier), got, tc.want)
		}
	}
}
