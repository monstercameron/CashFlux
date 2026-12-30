// SPDX-License-Identifier: MIT

package adminrpc

import "time"

// SubscriptionIncome reports monthly recurring revenue before fees using exact
// integer minor units.
type SubscriptionIncome struct {
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
	Unpriced int64  `json:"unpriced"`
}

// EmptyRequest is sent to procedures that take no input fields.
type EmptyRequest struct{}

// OverviewResponse summarizes installation totals for the operator console.
type OverviewResponse struct {
	TotalUsers        int64               `json:"totalUsers"`
	SubsActive        int64               `json:"subsActive"`
	SubsTrialing      int64               `json:"subsTrialing"`
	SubsPastDue       int64               `json:"subsPastDue"`
	SubsCanceled      int64               `json:"subsCanceled"`
	EstimatedMRRCents int64               `json:"estimatedMrrCents"`
	Income            *SubscriptionIncome `json:"income,omitempty"`
	TotalBlobBytes    int64               `json:"totalBlobBytes"`
	TodayRequests     int64               `json:"todayRequests"`
	TodayTokens       int64               `json:"todayTokens"`
	Day               string              `json:"day"`
}

// UserRow is one tenant-safe account row in the operator users table.
type UserRow struct {
	ID                 string `json:"id"`
	Provider           string `json:"provider"`
	Email              string `json:"email"`
	CreatedAt          string `json:"createdAt"`
	SubscriptionPlan   string `json:"subscriptionPlan,omitempty"`
	SubscriptionStatus string `json:"subscriptionStatus,omitempty"`
	Role               string `json:"role"`
	Username           string `json:"username,omitempty"`
	Suspended          bool   `json:"suspended,omitempty"`
	Workspaces         int    `json:"workspaces"`
	Devices            int    `json:"devices"`
	LastSyncAt         string `json:"lastSyncAt,omitempty"`
	PendingDevices     int    `json:"pendingDevices,omitempty"`
}

// ListUsersRequest pages and optionally filters the operator users table.
type ListUsersRequest struct {
	Limit  int    `json:"limit,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Query  string `json:"query,omitempty"`
}

// ListUsersResponse returns one page of user rows.
type ListUsersResponse struct {
	Users   []UserRow `json:"users"`
	Limit   int       `json:"limit"`
	Offset  int       `json:"offset"`
	Query   string    `json:"query,omitempty"`
	HasMore bool      `json:"hasMore"`
}

// CreateUserRequest creates a new local username/password account.
type CreateUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role,omitempty"`
}

// CreateUserResponse returns the new account and its one-time recovery code.
type CreateUserResponse struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	RecoveryCode string `json:"recoveryCode"`
}

// UserIDRequest identifies a single user account.
type UserIDRequest struct {
	UserID string `json:"userId"`
}

// UserDetailResponse summarizes one user account for support and management.
type UserDetailResponse struct {
	ID                             string `json:"id"`
	Provider                       string `json:"provider"`
	Email                          string `json:"email"`
	CreatedAt                      string `json:"createdAt"`
	Username                       string `json:"username,omitempty"`
	Role                           string `json:"role"`
	SubscriptionPlan               string `json:"subscriptionPlan,omitempty"`
	SubscriptionStatus             string `json:"subscriptionStatus,omitempty"`
	CurrentPeriodEnd               string `json:"currentPeriodEnd,omitempty"`
	TrialEnd                       string `json:"trialEnd,omitempty"`
	WorkspaceCount                 int    `json:"workspaceCount"`
	BlobBytes                      int64  `json:"blobBytes"`
	BlobBytesLimit                 int64  `json:"blobBytesLimit"`
	UsageTodayRequests             int64  `json:"usageTodayRequests"`
	UsageTodayTokens               int64  `json:"usageTodayTokens"`
	UsageTodayEstimatedCostNanoUSD int64  `json:"usageTodayEstimatedCostNanoUsd"`
	UsageTodayCostIncomplete       bool   `json:"usageTodayCostIncomplete"`
	Suspended                      bool   `json:"suspended"`
}

// UsageRow holds one day of AI proxy usage for a user.
type UsageRow struct {
	UserID               string `json:"userId"`
	Day                  string `json:"day"`
	Requests             int64  `json:"requests"`
	Tokens               int64  `json:"tokens"`
	EstimatedCostNanoUSD int64  `json:"estimatedCostNanoUsd"`
	CostIncomplete       bool   `json:"costIncomplete"`
}

// GetUserUsageRequest requests a user's recent daily usage history.
type GetUserUsageRequest struct {
	UserID string `json:"userId"`
	Days   int    `json:"days,omitempty"`
}

// UserUsageResponse returns a newest-first window of daily usage rows.
type UserUsageResponse struct {
	UserID string     `json:"userId"`
	Days   int        `json:"days"`
	Usage  []UsageRow `json:"usage"`
}

// UpdateUserRequest changes identity fields on an existing account.
type UpdateUserRequest struct {
	UserID   string `json:"userId"`
	Username string `json:"username,omitempty"`
	Role     string `json:"role,omitempty"`
}

// SetUserPlanRequest overrides the plan and/or status on a user's subscription.
type SetUserPlanRequest struct {
	UserID string `json:"userId"`
	Plan   string `json:"plan,omitempty"`
	Status string `json:"status,omitempty"`
}

// SetUserSuspendedRequest blocks or reinstates an account.
type SetUserSuspendedRequest struct {
	UserID    string `json:"userId"`
	Suspended bool   `json:"suspended"`
}

// ActionResponse is the uniform reply for user management actions.
type ActionResponse struct {
	OK     bool   `json:"ok"`
	Action string `json:"action"`
	UserID string `json:"userId"`
	Detail string `json:"detail,omitempty"`
}

// ProvisionalDeleteResponse confirms removal of a provisional device account.
type ProvisionalDeleteResponse struct {
	OK     bool   `json:"ok"`
	UserID string `json:"userId"`
}

// PendingDeviceResponse is one unresolved device access request.
type PendingDeviceResponse struct {
	DeviceID    string `json:"deviceId"`
	Label       string `json:"label"`
	RequestedAt string `json:"requestedAt"`
	ExpiresAt   string `json:"expiresAt"`
}

// ListPendingDevicesResponse lists unresolved device access requests.
type ListPendingDevicesResponse struct {
	Devices []PendingDeviceResponse `json:"devices"`
}

// DeviceIDRequest identifies a pending or resolved device request.
type DeviceIDRequest struct {
	DeviceID string `json:"deviceId"`
}

// AttachDeviceRequest approves a pending device onto an existing account.
type AttachDeviceRequest struct {
	DeviceID string `json:"deviceId"`
	UserID   string `json:"userId"`
}

// PendingDeviceDecisionResponse reports an operator decision on a device request.
// PairingCode is returned once on approve, attach, and reissue.
type PendingDeviceDecisionResponse struct {
	OK          bool   `json:"ok"`
	Action      string `json:"action"`
	DeviceID    string `json:"deviceId"`
	PairingCode string `json:"pairingCode,omitempty"`
}

// DeviceResponse describes one device request's lifecycle without disclosing
// any pairing code.
type DeviceResponse struct {
	DeviceID       string `json:"deviceId"`
	Label          string `json:"label"`
	Status         string `json:"status"`
	UserID         string `json:"userId,omitempty"`
	RequestedAt    string `json:"requestedAt"`
	ExpiresAt      string `json:"expiresAt"`
	ResolvedAt     string `json:"resolvedAt,omitempty"`
	ResolvedBy     string `json:"resolvedBy,omitempty"`
	RedeemedAt     string `json:"redeemedAt,omitempty"`
	HasPairingCode bool   `json:"hasPairingCode"`
	Reissuable     bool   `json:"reissuable"`
}

// ListDevicesRequest lists device lifecycle rows, optionally for one account.
type ListDevicesRequest struct {
	UserID string `json:"userId,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// ListDevicesResponse lists device lifecycle rows.
type ListDevicesResponse struct {
	Devices []DeviceResponse `json:"devices"`
}

// WorkspaceInfo exposes only blind workspace metadata to operators. Readable
// household names are deliberately excluded from the Wire contract.
type WorkspaceInfo struct {
	WorkspaceID string `json:"workspaceId"`
	Deleted     bool   `json:"deleted"`
	Version     int64  `json:"version"`
	UpdatedAt   string `json:"updatedAt"`
	DeviceID    string `json:"deviceId,omitempty"`
}

// AccessViewResponse summarizes the workspaces and devices linked to one account.
type AccessViewResponse struct {
	UserID     string           `json:"userId"`
	Username   string           `json:"username,omitempty"`
	Email      string           `json:"email,omitempty"`
	Provider   string           `json:"provider"`
	Role       string           `json:"role"`
	Suspended  bool             `json:"suspended"`
	CreatedAt  string           `json:"createdAt"`
	Workspaces []WorkspaceInfo  `json:"workspaces"`
	Devices    []DeviceResponse `json:"devices"`
	LastSyncAt string           `json:"lastSyncAt,omitempty"`
}

// GetUsageRequest queries the caller's own daily usage for a single date.
type GetUsageRequest struct {
	Day string `json:"day,omitempty"`
}

// UsageResponse returns daily usage totals for the authenticated operator.
type UsageResponse struct {
	UserID               string `json:"userId"`
	Day                  string `json:"day"`
	Requests             int64  `json:"requests"`
	Tokens               int64  `json:"tokens"`
	EstimatedCostNanoUSD int64  `json:"estimatedCostNanoUsd"`
	CostIncomplete       bool   `json:"costIncomplete"`
}

// AuditEvent describes one append-only, hash-chained security event.
type AuditEvent struct {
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

// ListAuditEventsRequest pages audit events. When AfterID is nil, the latest
// events are returned; when non-nil, events with id > *AfterID follow.
type ListAuditEventsRequest struct {
	AfterID *int64 `json:"afterId,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

// ListAuditEventsResponse returns audit events oldest-first.
type ListAuditEventsResponse struct {
	Events []AuditEvent `json:"events"`
}

// CollectionChange reports the outcome of merging one dataset collection.
type CollectionChange struct {
	Name       string `json:"name"`
	Added      int    `json:"added"`
	Conflicts  int    `json:"conflicts"`
	Identical  int    `json:"identical"`
	TargetOnly int    `json:"targetOnly"`
	Total      int    `json:"total"`
}

// MergeReport summarizes a dataset merge preview or commit.
type MergeReport struct {
	Policy                 string             `json:"policy"`
	Collections            []CollectionChange `json:"collections"`
	TotalAdded             int                `json:"totalAdded"`
	Conflicts              int                `json:"conflicts"`
	KeptFromTarget         []string           `json:"keptFromTarget,omitempty"`
	UnmergeableCollections []string           `json:"unmergeableCollections,omitempty"`
}

// MigrationPreviewRequest asks what a migration would do.
type MigrationPreviewRequest struct {
	Mode              string `json:"mode,omitempty"`
	SourceUserID      string `json:"sourceUserId"`
	TargetUserID      string `json:"targetUserId"`
	WorkspaceID       string `json:"workspaceId"`
	TargetWorkspaceID string `json:"targetWorkspaceId,omitempty"`
	Policy            string `json:"policy,omitempty"`
}

// MigrationPreviewResponse reports the projected effect of a migration.
type MigrationPreviewResponse struct {
	Mode              string       `json:"mode"`
	SourceUserID      string       `json:"sourceUserId"`
	TargetUserID      string       `json:"targetUserId"`
	WorkspaceID       string       `json:"workspaceId"`
	SourceBytes       int          `json:"sourceBytes"`
	SourceVersion     int64        `json:"sourceVersion"`
	SourceUpdated     string       `json:"sourceUpdatedAt,omitempty"`
	SourceBlobs       int          `json:"sourceBlobs"`
	TargetExists      bool         `json:"targetExists"`
	TargetBytes       int          `json:"targetBytes,omitempty"`
	TargetVersion     int64        `json:"targetVersion,omitempty"`
	TargetUpdated     string       `json:"targetUpdatedAt,omitempty"`
	TargetBlobs       int          `json:"targetBlobs,omitempty"`
	TargetWorkspaceID string       `json:"targetWorkspaceId,omitempty"`
	Warnings          []string     `json:"warnings,omitempty"`
	Blocked           bool         `json:"blocked"`
	Reason            string       `json:"reason,omitempty"`
	Merge             *MergeReport `json:"merge,omitempty"`
}

// MigrationCommitRequest performs a migration after repeating the changing
// workspace id in Confirm.
type MigrationCommitRequest struct {
	Mode              string `json:"mode,omitempty"`
	SourceUserID      string `json:"sourceUserId"`
	TargetUserID      string `json:"targetUserId"`
	WorkspaceID       string `json:"workspaceId"`
	TargetWorkspaceID string `json:"targetWorkspaceId,omitempty"`
	Policy            string `json:"policy,omitempty"`
	Confirm           string `json:"confirm"`
}

// MigrationCommitResponse reports a committed migration and optional merge counts.
type MigrationCommitResponse struct {
	Mode            string       `json:"mode"`
	WorkspaceID     string       `json:"workspaceId"`
	SourceUserID    string       `json:"sourceUserId"`
	TargetUserID    string       `json:"targetUserId"`
	ArchivedVersion int64        `json:"archivedVersion,omitempty"`
	CommittedAt     string       `json:"committedAt"`
	Warnings        []string     `json:"warnings,omitempty"`
	Merge           *MergeReport `json:"merge,omitempty"`
}

// MigrationRollbackRequest restores an archived snapshot version.
type MigrationRollbackRequest struct {
	UserID      string `json:"userId"`
	WorkspaceID string `json:"workspaceId"`
	Version     int64  `json:"version"`
	Confirm     string `json:"confirm"`
}

// MigrationRollbackResponse reports a completed rollback.
type MigrationRollbackResponse struct {
	Mode            string `json:"mode"`
	WorkspaceID     string `json:"workspaceId"`
	SourceUserID    string `json:"sourceUserId"`
	TargetUserID    string `json:"targetUserId"`
	ArchivedVersion int64  `json:"archivedVersion,omitempty"`
	CommittedAt     string `json:"committedAt"`
}
