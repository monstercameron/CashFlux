// SPDX-License-Identifier: MIT

package backendrpc

import "time"

// MethodAccountGetEntitlement is the AccountService.GetEntitlement full method
// name (TODOS.md C431). It must stay in lockstep with the generated
// backendrpcpb.AccountService_GetEntitlement_FullMethodName constant;
// proto_contract_test.go asserts the correspondence.
const MethodAccountGetEntitlement = "/cashflux.v1.AccountService/GetEntitlement"

// GetEntitlementRequest asks whether the caller's account may use cloud sync
// right now, and why not if it can't.
type GetEntitlementRequest struct{}

// GetEntitlementResponse is a thin read of the same entitlement logic
// IsCloudActive already backs (see internal/server/entitlements.go) plus the
// storage-quota figures a Custom Sync toggle screen needs before enrolling.
type GetEntitlementResponse struct {
	Active     bool   `json:"active"`
	Reason     string `json:"reason"`
	BytesUsed  int64  `json:"bytesUsed"`
	BytesLimit int64  `json:"bytesLimit"`
	PlanTier   string `json:"planTier,omitempty"`
}

// Entitlement reason strings, aligned with the existing ErrorReason-style
// taxonomy (internal/server/errors.go) so a client branches on a stable value.
const (
	EntitlementReasonOK                   = "ok"
	EntitlementReasonBillingLapsed        = "billing_lapsed"
	EntitlementReasonAdminSuspended       = "admin_suspended"
	EntitlementReasonPlanTierInsufficient = "plan_tier_insufficient"
)

// ExportAccountRequest asks for the caller's own server-side account export.
type ExportAccountRequest struct{}

// ExportUser mirrors the JSON shape of server.User inside AccountExport.
type ExportUser struct {
	ID        string
	Provider  string
	Subject   string
	Email     string
	Username  string
	Role      string
	CreatedAt time.Time
}

// ExportWorkspace mirrors the JSON shape of server.Workspace inside AccountExport.
type ExportWorkspace struct {
	ID        string
	UserID    string
	Name      string
	Color     string
	Sort      int
	Deleted   bool
	Version   int64
	UpdatedAt time.Time
	DeviceID  string
}

// ExportSnapshot mirrors the JSON shape of server.Snapshot inside AccountExport.
type ExportSnapshot struct {
	UserID      string
	WorkspaceID string
	Dataset     []byte
	Version     int64
	UpdatedAt   time.Time
}

// ExportSealedWorkspace says what the server keeps of a household that devices sync sealed: how much it
// is and when it came. The server cannot read the records, and Note says how to take them along.
type ExportSealedWorkspace struct {
	WorkspaceID  string    `json:"workspaceId"`
	Changes      int64     `json:"changes"`
	Bytes        int64     `json:"bytes"`
	LastReceived time.Time `json:"lastReceived,omitzero"`
	Deleted      bool      `json:"deleted"`
	Note         string    `json:"note"`
}

// ExportBlob mirrors the JSON shape of server.Blob inside AccountExport.
type ExportBlob struct {
	Hash      string
	Size      int64
	Mime      string
	Name      string
	CreatedAt time.Time
}

// ExportUsage mirrors the JSON shape of server.Usage inside AccountExport.
type ExportUsage struct {
	UserID               string
	Day                  string
	Requests             int64
	Tokens               int64
	EstimatedCostNanoUSD int64 `json:"estimatedCostNanoUsd"`
	CostIncomplete       bool  `json:"costIncomplete"`
}

// ExportSubscription mirrors the JSON shape of server.Subscription inside AccountExport.
type ExportSubscription struct {
	UserID               string
	Provider             string
	ProviderCustomer     string
	ProviderSubscription string
	Status               string
	Plan                 string
	CurrentPeriodEnd     time.Time
	TrialEnd             time.Time
	UpdatedAt            time.Time
	LastEventAt          time.Time
}

// ExportAuditEvent mirrors the JSON shape of server.AuditEvent inside AccountExport.
type ExportAuditEvent struct {
	ID           int64     `json:"id"`
	Timestamp    time.Time `json:"timestamp"`
	ActorID      string    `json:"actorId"`
	Action       string    `json:"action"`
	TargetType   string    `json:"targetType"`
	TargetID     string    `json:"targetId"`
	IP           string    `json:"ip,omitempty"`
	RequestID    string    `json:"requestId,omitempty"`
	PreviousHash string    `json:"previousHash"`
	Hash         string    `json:"hash"`
}

// ExportAccountResponse mirrors server.AccountExport without password, token,
// or recovery hashes.
type ExportAccountResponse struct {
	ExportedAt      time.Time               `json:"exportedAt"`
	User            ExportUser              `json:"user"`
	Workspaces      []ExportWorkspace       `json:"workspaces"`
	Snapshots       []ExportSnapshot        `json:"snapshots"`
	Sealed          []ExportSealedWorkspace `json:"sealed"`
	Blobs           []ExportBlob            `json:"blobs"`
	Usage           []ExportUsage           `json:"usage"`
	Subscription    *ExportSubscription     `json:"subscription,omitempty"`
	AIKeyProviders  []string                `json:"aiKeyProviders"`
	AuditEvents     []ExportAuditEvent      `json:"auditEvents"`
	RefreshSessions int                     `json:"refreshSessions"`
}

// DeleteOwnAccountRequest asks to permanently delete the caller's own account.
type DeleteOwnAccountRequest struct{}

// DeleteOwnAccountResponse reports whether the caller's account was deleted.
type DeleteOwnAccountResponse struct {
	Deleted bool `json:"deleted"`
}

// MintPairingCodeRequest asks for a short-lived single-use device pairing code.
type MintPairingCodeRequest struct{}

// MintPairingCodeResponse carries the minted pairing code and RFC3339 expiry.
type MintPairingCodeResponse struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expiresAt"`
}
