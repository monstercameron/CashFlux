// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

func syncRPCKeyAndPairingOptions(cfg Config, store *Store, svc *BlobSyncService) []wire.Option {
	return []wire.Option{
		wire.WithProcedure(syncrpc.GetKeyring, func(ctx context.Context, req backendrpc.GetKeyringRequest) (backendrpc.GetKeyringResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.GetKeyringResponse{}, err
			}
			if err := validateNames(req.Workspace); err != nil {
				return backendrpc.GetKeyringResponse{}, err
			}
			resp, err := svc.GetKeyring(ctx, req)
			if err != nil {
				return backendrpc.GetKeyringResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncGetKeyring)),
		wire.WithProcedure(syncrpc.PutKeyring, func(ctx context.Context, req backendrpc.PutKeyringRequest) (backendrpc.PutKeyringResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.PutKeyringResponse{}, err
			}
			if err := validateNames(req.Workspace); err != nil {
				return backendrpc.PutKeyringResponse{}, err
			}
			if err := validateKeyringBlob(req.Blob); err != nil {
				return backendrpc.PutKeyringResponse{}, err
			}
			resp, err := svc.PutKeyring(ctx, req)
			if err != nil {
				return backendrpc.PutKeyringResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncPutKeyring)),
		wire.WithProcedure(syncrpc.DeleteWorkspace, func(ctx context.Context, req backendrpc.BlobSyncDeleteWorkspaceRequest) (backendrpc.BlobSyncDeleteWorkspaceResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.BlobSyncDeleteWorkspaceResponse{}, err
			}
			if err := validateNames(req.Workspace); err != nil {
				return backendrpc.BlobSyncDeleteWorkspaceResponse{}, err
			}
			resp, err := svc.DeleteWorkspace(ctx, req)
			if err != nil {
				return backendrpc.BlobSyncDeleteWorkspaceResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncDelete)),
		wire.WithProcedure(syncrpc.CreatePairing, func(ctx context.Context, req backendrpc.CreatePairingRequest) (backendrpc.CreatePairingResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.CreatePairingResponse{}, err
			}
			if err := validatePairingID(req.ID); err != nil {
				return backendrpc.CreatePairingResponse{}, err
			}
			if err := validateSealedBlob(req.Blob); err != nil {
				return backendrpc.CreatePairingResponse{}, err
			}
			resp, err := svc.CreatePairing(ctx, req)
			if err != nil {
				return backendrpc.CreatePairingResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncCreatePair)),
		wire.WithProcedure(syncrpc.ClaimPairing, func(ctx context.Context, req backendrpc.ClaimPairingRequest) (backendrpc.ClaimPairingResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.ClaimPairingResponse{}, err
			}
			if err := validateNames(req.ID); err != nil {
				return backendrpc.ClaimPairingResponse{}, err
			}
			resp, err := svc.ClaimPairing(ctx, req)
			if err != nil {
				return backendrpc.ClaimPairingResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncClaimPair)),
		wire.WithProcedure(syncrpc.ListWorkspaces, func(ctx context.Context, req backendrpc.ListSealedWorkspacesRequest) (backendrpc.ListSealedWorkspacesResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.ListSealedWorkspacesResponse{}, err
			}
			resp, err := svc.ListWorkspaces(ctx, req)
			if err != nil {
				return backendrpc.ListSealedWorkspacesResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncListWorkspaces)),
		wire.WithProcedure(syncrpc.PutWorkspace, func(ctx context.Context, req backendrpc.PutSealedWorkspaceRequest) (backendrpc.PutSealedWorkspaceResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.PutSealedWorkspaceResponse{}, err
			}
			if err := validateNames(req.ID, req.DeviceID); err != nil {
				return backendrpc.PutSealedWorkspaceResponse{}, err
			}
			if err := validateWorkspaceLabel(req.Label); err != nil {
				return backendrpc.PutSealedWorkspaceResponse{}, err
			}
			resp, err := svc.PutWorkspace(ctx, req)
			if err != nil {
				return backendrpc.PutSealedWorkspaceResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncPutWorkspace)),
		wire.WithProcedure(syncrpc.ResealWorkspace, func(ctx context.Context, req backendrpc.ResealWorkspaceRequest) (backendrpc.ResealWorkspaceResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.ResealWorkspaceResponse{}, err
			}
			if err := validateNames(req.Workspace, req.Mark.ChangeID, req.Mark.DeviceID); err != nil {
				return backendrpc.ResealWorkspaceResponse{}, err
			}
			resp, err := svc.ResealWorkspace(ctx, req)
			if err != nil {
				return backendrpc.ResealWorkspaceResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodBlobSyncReseal)),
	}
}

// minPairingIDBytes is how long an id is at least that a client makes itself.
// 128 random bits take 22 characters of base64. A short one can be guessed or
// taken before the device that means it.
const minPairingIDBytes = 22

// validatePairingID lets an empty id through: then the server makes one.
func validatePairingID(id string) error {
	if id != "" && len(id) < minPairingIDBytes {
		return rpc.Error(http.StatusBadRequest, "invalid_argument", "a pairing id is too short")
	}
	return validateNames(id)
}

func validateKeyringBlob(blob []byte) error {
	if !keyring.IsSealed(blob) {
		return rpc.Error(http.StatusBadRequest, syncrpc.CodeUnsealedData, "payload must be a canonical keyring v2 blob")
	}
	return nil
}
