package user

// The reasons an account change gives for ending the account's MCP connections:
// the connection_reason of the connections_revoked audit entry (DESIGN,
// "Connections die with the owner's authority, and with recovery"). The owner's
// own "sign out everywhere" has its own, connection.ReasonOwnerSignOut, because
// the connection domain deletes those itself.
const (
	ConnReasonRoleChange    = "role_change"
	ConnReasonDisabled      = "disabled"
	ConnReasonDeleted       = "deleted"
	ConnReasonPasswordReset = "password_reset"
	ConnReasonMFAReset      = "mfa_reset"
	ConnReasonUnlocked      = "unlocked"
	ConnReasonOwnerPassword = "owner_password"
	// ConnReasonPasskeyRemoved is an administrator removing another person's passkey.
	ConnReasonPasskeyRemoved = "passkey_removed_by_admin"
	// ConnReasonOwnerFactorChange is the owner's own "Also disconnect connected
	// apps" box on a change to their factors (adding, replacing or removing one).
	ConnReasonOwnerFactorChange = "owner_factor_change"
)
