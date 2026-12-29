// SPDX-License-Identifier: MIT

package backendrpc

// BlobSync method names identify the v2 service methods on the JSON gRPC wire.
const (
	MethodBlobSyncAppendChanges  = "/cashflux.v2.BlobSync/AppendChanges"
	MethodBlobSyncListChanges    = "/cashflux.v2.BlobSync/ListChanges"
	MethodBlobSyncPutSnapshot    = "/cashflux.v2.BlobSync/PutSnapshot"
	MethodBlobSyncGetSnapshot    = "/cashflux.v2.BlobSync/GetSnapshot"
	MethodBlobSyncGetKeyring     = "/cashflux.v2.BlobSync/GetKeyring"
	MethodBlobSyncPutKeyring     = "/cashflux.v2.BlobSync/PutKeyring"
	MethodBlobSyncDelete         = "/cashflux.v2.BlobSync/DeleteWorkspace"
	MethodBlobSyncCreatePair     = "/cashflux.v2.BlobSync/CreatePairing"
	MethodBlobSyncClaimPair      = "/cashflux.v2.BlobSync/ClaimPairing"
	MethodBlobSyncWatch          = "/cashflux.v2.BlobSync/Watch"
	MethodBlobSyncListWorkspaces = "/cashflux.v2.BlobSync/ListWorkspaces"
	MethodBlobSyncPutWorkspace   = "/cashflux.v2.BlobSync/PutWorkspace"
	MethodBlobSyncReseal         = "/cashflux.v2.BlobSync/ResealWorkspace"
)

// BlobChange carries one opaque encrypted change and its server-assigned sequence.
type BlobChange struct {
	ChangeID  string `json:"changeId"`
	DeviceID  string `json:"deviceId"`
	Blob      []byte `json:"blob"`
	Seq       int64  `json:"seq,omitempty"`
	ChainHash string `json:"chainHash,omitempty"`
}

// AppendChangesRequest appends one encrypted batch to a workspace log.
type AppendChangesRequest struct {
	Workspace string       `json:"workspace"`
	Changes   []BlobChange `json:"changes"`
	// Snapshot requests the snapshot size limit for one conditional append.
	Snapshot bool `json:"snapshot,omitempty"`
	// ExpectedHead binds a write to the log prefix this device actually applied.
	ExpectedHead *int64 `json:"expectedHead,omitempty"`
	// ExpectedHash binds an ExpectedHead write to the server's chain hash at ExpectedHead.
	ExpectedHash string `json:"expectedHash,omitempty"`
	// BaseSeq and BaseHash let record appends verify the server's history at BaseSeq
	// still matches what this device applied, without blocking concurrent appends on the
	// same timeline.
	BaseSeq  *int64 `json:"baseSeq,omitempty"`
	BaseHash string `json:"baseHash,omitempty"`
}

// AppendChangesResponse returns the stable sequence for each requested change.
type AppendChangesResponse struct {
	Seqs      []int64  `json:"seqs"`
	Stale     bool     `json:"stale,omitempty"`
	Head      int64    `json:"head,omitempty"`
	HeadHash  string   `json:"headHash,omitempty"`
	SeqHashes []string `json:"seqHashes,omitempty"`
}

// ListChangesRequest pages the change log after a sequence cursor.
type ListChangesRequest struct {
	Workspace string `json:"workspace"`
	Since     int64  `json:"since"`
	Limit     int    `json:"limit"`
}

// ListChangesResponse returns changes and the current workspace head.
type ListChangesResponse struct {
	Changes          []BlobChange `json:"changes"`
	Head             int64        `json:"head"`
	HeadHash         string       `json:"headHash,omitempty"`
	SinceHash        string       `json:"sinceHash,omitempty"`
	SinceHashUnknown bool         `json:"sinceHashUnknown,omitempty"`
}

// PutSnapshotRequest stores an opaque snapshot covering a log sequence.
type PutSnapshotRequest struct {
	Workspace string `json:"workspace"`
	CoversSeq int64  `json:"coversSeq"`
	Blob      []byte `json:"blob"`
}

// PutSnapshotResponse reports whether the snapshot advanced the stored cursor.
type PutSnapshotResponse struct {
	Accepted bool `json:"accepted"`
}

// ResealWorkspaceRequest is a household sealed with another passcode, in place of everything the server has of
// it. Head and HeadHash are what the device has read, and the server refuses when there is more by now.
type ResealWorkspaceRequest struct {
	Workspace string `json:"workspace"`
	Head      int64  `json:"head"`
	HeadHash  string `json:"headHash"`
	// Changes are the last ones up to Head, with only Seq and Blob. Earlier ones are deleted, because
	// Snapshot has them.
	Changes []BlobChange `json:"changes,omitempty"`
	// Mark is the first change with the new seal, so that every device notices. It says nothing itself.
	Mark BlobChange `json:"mark"`
	// Snapshot is the household at Head, and Label its name.
	Snapshot []byte `json:"snapshot"`
	Label    []byte `json:"label"`
}

// ResealWorkspaceResponse has the head after it. Stale means that nothing was changed.
type ResealWorkspaceResponse struct {
	Stale    bool   `json:"stale,omitempty"`
	Head     int64  `json:"head,omitempty"`
	HeadHash string `json:"headHash,omitempty"`
}

// GetSnapshotRequest asks for the newest snapshot in a workspace.
type GetSnapshotRequest struct {
	Workspace string `json:"workspace"`
}

// GetSnapshotResponse contains the newest snapshot when one exists.
type GetSnapshotResponse struct {
	Found      bool   `json:"found"`
	CoversSeq  int64  `json:"coversSeq"`
	CoversHash string `json:"coversHash,omitempty"`
	Blob       []byte `json:"blob,omitempty"`
}

// GetKeyringRequest asks for a workspace's opaque wrapped-key blob.
type GetKeyringRequest struct {
	Workspace string `json:"workspace"`
}

// GetKeyringResponse returns the stored wrapped-key version when present.
type GetKeyringResponse struct {
	Found   bool   `json:"found"`
	Version int64  `json:"version"`
	Blob    []byte `json:"blob,omitempty"`
}

// PutKeyringRequest updates a wrapped-key blob with compare-and-swap.
type PutKeyringRequest struct {
	Workspace       string `json:"workspace"`
	ExpectedVersion int64  `json:"expectedVersion"`
	Blob            []byte `json:"blob"`
}

// PutKeyringResponse reports the observed version and whether it advanced.
type PutKeyringResponse struct {
	Version int64 `json:"version"`
	Updated bool  `json:"updated"`
}

// BlobSyncDeleteWorkspaceRequest tombstones a workspace log.
type BlobSyncDeleteWorkspaceRequest struct {
	Workspace string `json:"workspace"`
}

// BlobSyncDeleteWorkspaceResponse reports whether a tombstone was written.
type BlobSyncDeleteWorkspaceResponse struct {
	Deleted bool `json:"deleted"`
}

// CreatePairingRequest places an opaque device-pairing envelope in the relay.
type CreatePairingRequest struct {
	ID         string `json:"id"`
	Blob       []byte `json:"blob"`
	TTLSeconds int64  `json:"ttlSeconds"`
}

// CreatePairingResponse returns the relay's expiration time.
type CreatePairingResponse struct {
	ID        string `json:"id"`
	ExpiresAt string `json:"expiresAt"`
}

// ClaimPairingRequest consumes a relay envelope by its id.
type ClaimPairingRequest struct {
	ID string `json:"id"`
}

// ClaimPairingResponse contains the opaque relay envelope when found.
type ClaimPairingResponse struct {
	Found bool   `json:"found"`
	Blob  []byte `json:"blob,omitempty"`
}

// WatchRequest subscribes to a workspace head beginning at a cursor.
type WatchRequest struct {
	Workspace string `json:"workspace"`
	Since     int64  `json:"since"`
}

// WatchEvent announces a newer workspace head sequence.
type WatchEvent struct {
	Workspace string `json:"workspace"`
	Head      int64  `json:"head"`
}

// SealedWorkspace is a workspace registry row carried over the blind Wire API.
// Label holds a sealed cryptobox envelope (at most 4 KiB). OldName is returned
// only for legacy rows created before a sealed label existed.
type SealedWorkspace struct {
	ID        string `json:"id"`
	Deleted   bool   `json:"deleted,omitempty"`
	Version   int64  `json:"version,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	DeviceID  string `json:"deviceId,omitempty"`
	Label     []byte `json:"label,omitempty"`
	OldName   string `json:"oldName,omitempty"`
}

// ListSealedWorkspacesRequest asks for the caller's workspaces over Wire.
type ListSealedWorkspacesRequest struct {
	IncludeDeleted bool `json:"includeDeleted,omitempty"`
}

// ListSealedWorkspacesResponse returns the caller's workspaces with sealed labels.
type ListSealedWorkspacesResponse struct {
	Workspaces []SealedWorkspace `json:"workspaces"`
}

// PutSealedWorkspaceRequest stores or updates a workspace with a sealed label only.
// Readable name, color, and deleted fields are intentionally absent: deletion has
// its own call so a rename can never resurrect a deleted household.
type PutSealedWorkspaceRequest struct {
	ID       string `json:"id"`
	DeviceID string `json:"deviceId,omitempty"`
	Label    []byte `json:"label"`
	// Seen is the last change that the device has read. Before ResealWorkspace's mark its name is refused.
	Seen int64 `json:"seen,omitempty"`
}

// PutSealedWorkspaceResponse returns the stored workspace row.
type PutSealedWorkspaceResponse struct {
	Accepted  bool            `json:"accepted"`
	Workspace SealedWorkspace `json:"workspace"`
}
