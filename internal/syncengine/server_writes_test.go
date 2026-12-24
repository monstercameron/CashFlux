// SPDX-License-Identifier: MIT

package syncengine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestServerWriteCallSitesAreAudited lists every non-test place outside
// internal/server and internal/backendrpc that puts a snapshot, appends a
// change batch, puts a legacy workspace, or deletes a workspace on the server.
// Adding a new write path fails this test until it is reviewed for newer-schema
// protection and added to the allowlist.
func TestServerWriteCallSitesAreAudited(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	watchedMethods := map[string]bool{
		"MethodBlobSyncAppendChanges": true,
		"MethodBlobSyncPutSnapshot":   true,
		"MethodBlobSyncDelete":        true,
		"MethodSyncPutWorkspace":      true,
		"MethodSyncDeleteWorkspace":   true,
	}
	watchedCalls := map[string]bool{
		"AppendChanges":          true,
		"PutSnapshot":            true,
		"DeleteWorkspace":        true,
		"pushWorkspaceRPC":       true,
		"pushDatasetToWorkspace": true,
	}

	want := map[string]bool{
		// Worker and serverlink binary-framing proxies (do not initiate writes themselves).
		"cmd/cashflux-services/main.go handleUnary -> MethodSyncPutWorkspace":    true,
		"cmd/cashflux-services/main.go handleUnary -> MethodBlobSyncPutSnapshot": true,
		"internal/app/rpcworker.go invokeWorkerRPC -> MethodSyncPutWorkspace":    true,
		"internal/app/rpcworker.go invokeWorkerRPC -> MethodBlobSyncPutSnapshot": true,
		"internal/serverlink/carry.go <pkg> -> MethodSyncPutWorkspace":           true,
		"internal/serverlink/carry.go <pkg> -> MethodBlobSyncPutSnapshot":        true,

		// The GoWebFrameWire caller carries what the engine and websync hand it (does not initiate writes itself).
		"internal/serverlink/wire.go <pkg> -> MethodBlobSyncAppendChanges":                 true,
		"internal/serverlink/wire.go <pkg> -> MethodBlobSyncDelete":                        true,
		"internal/serverlink/wire.go InvokeWithBinaryRequest -> MethodBlobSyncPutSnapshot": true,
		"internal/serverlink/wire.go InvokeWithBinaryRequest -> PutSnapshot":               true,

		// v2 BlobSync transport and engine (all guarded by pull-before-push,
		// store.Newer, and BatchFormatVersion check; websync also gates on AllowUpload).
		"internal/app/sync_v2_adapter.go AppendChanges -> MethodBlobSyncAppendChanges": true,
		"internal/app/sync_v2_adapter.go PutSnapshot -> MethodBlobSyncPutSnapshot":     true,
		"internal/websync/engine.go AppendChanges -> MethodBlobSyncAppendChanges":      true,
		"internal/websync/engine.go PutSnapshot -> MethodBlobSyncPutSnapshot":          true,
		"internal/websync/sync.go DeleteServerCopy -> MethodBlobSyncDelete":            true,
		"internal/syncengine/engine.go pushOutboxLocked -> AppendChanges":              true,
		"internal/syncengine/engine.go maybeUploadSnapshotLocked -> PutSnapshot":       true,

		// Legacy v1 SyncService paths (separate server tables from v2 BlobSync;
		// guarded by hydrateBackendSyncDataset / remoteDatasetIsNewer against
		// replacing newer-schema v1 snapshots).
		"internal/app/sync_client.go flushBackendSyncQueue -> MethodSyncPutWorkspace":             true,
		"internal/app/sync_client.go flushBackendSyncQueue -> pushWorkspaceRPC":                   true,
		"internal/app/sync_client.go pushWorkspaceRPC -> MethodSyncPutWorkspace":                  true,
		"internal/app/sync_legacy_master.go reconcileLegacyClientConflict -> pushWorkspaceRPC":    true,
		"internal/app/workspacemigrateclient.go replaceRemoteWithLocal -> pushDatasetToWorkspace": true,
		"internal/app/workspacemigrateclient.go mergeWithRemote -> pushDatasetToWorkspace":        true,
		"internal/app/workspacemigrateclient.go pushDatasetToWorkspace -> MethodSyncPutWorkspace": true,
		"internal/app/cloud_danger.go cloudDeleteCopy -> MethodSyncDeleteWorkspace":               true,

		// Standalone load generator (benchmark tool, not part of the browser app).
		"internal/loadgen/driver.go doPush -> MethodSyncPutWorkspace": true,
	}

	got := map[string]bool{}
	fset := token.NewFileSet()
	for _, root := range []string{"cmd", "internal"} {
		base := filepath.Join(repoRoot, root)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if rel == "internal/server" || rel == "internal/backendrpc" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			inspectNode := func(owner string, root ast.Node) {
				ast.Inspect(root, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.SelectorExpr:
						if ident, ok := x.X.(*ast.Ident); ok && ident.Name == "backendrpc" && watchedMethods[x.Sel.Name] {
							got[rel+" "+owner+" -> "+x.Sel.Name] = true
						}
					case *ast.CallExpr:
						switch fun := x.Fun.(type) {
						case *ast.SelectorExpr:
							if watchedCalls[fun.Sel.Name] {
								got[rel+" "+owner+" -> "+fun.Sel.Name] = true
							}
						case *ast.Ident:
							if watchedCalls[fun.Name] {
								got[rel+" "+owner+" -> "+fun.Name] = true
							}
						}
					}
					return true
				})
			}
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if d.Body != nil {
						inspectNode(d.Name.Name, d.Body)
					}
				case *ast.GenDecl:
					inspectNode("<pkg>", d)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	var unexpected, missing []string
	for k := range got {
		if !want[k] {
			unexpected = append(unexpected, k)
		}
	}
	for k := range want {
		if !got[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(unexpected)
	sort.Strings(missing)
	if len(unexpected) > 0 {
		t.Errorf("unaudited server write call sites found (verify newer-schema safety before allowlisting):\n  %s", strings.Join(unexpected, "\n  "))
	}
	if len(missing) > 0 {
		t.Errorf("allowlisted server write call sites no longer exist (remove stale entries):\n  %s", strings.Join(missing, "\n  "))
	}
}
