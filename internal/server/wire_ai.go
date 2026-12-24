// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"net/http"

	"github.com/monstercameron/CashFlux/internal/accountrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/GoWebFrameWerks/rpc"
	"github.com/monstercameron/GoWebFrameWire/wire"
)

func aiRPCProcedureOptions(cfg Config, store *Store, svc *AIService, stop *stopSignal) []wire.Option {
	return []wire.Option{
		wire.WithProcedure(accountrpc.AISetKey, func(ctx context.Context, req backendrpc.SetKeyRequest) (backendrpc.SetKeyResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.SetKeyResponse{}, err
			}
			resp, err := svc.SetKey(ctx, req)
			if err != nil {
				return backendrpc.SetKeyResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodAISetKey)),
		wire.WithProcedure(accountrpc.AIListModels, func(ctx context.Context, req backendrpc.ListModelsRequest) (backendrpc.ListModelsResponse, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.ListModelsResponse{}, err
			}
			resp, err := svc.ListModelsRPC(ctx, req)
			if err != nil {
				return backendrpc.ListModelsResponse{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodAIListModels)),
		wire.WithProcedure(accountrpc.AIChat, func(ctx context.Context, req backendrpc.ChatRequest) (backendrpc.Completion, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.Completion{}, err
			}
			resp, err := svc.ChatRPC(ctx, req)
			if err != nil {
				return backendrpc.Completion{}, mapGRPCError(ctx, err)
			}
			return resp, nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodAIChat)),
		wire.WithProcedure(accountrpc.AIVision, func(ctx context.Context, req backendrpc.VisionRequest) (backendrpc.Completion, error) {
			ctx, err := attachVerifiedAuthUser(ctx)
			if err != nil {
				return backendrpc.Completion{}, err
			}
			out, err := svc.Vision(ctx, visionReqFromRPC(req))
			if err != nil {
				return backendrpc.Completion{}, mapGRPCError(ctx, err)
			}
			return completionToRPC(out), nil
		}, blobSyncAdmission(cfg, store, backendrpc.MethodAIVision)),
		wire.WithStream(accountrpc.AIChatStream, wireAIChatStreamHandler(svc, stop), blobSyncAdmission(cfg, store, backendrpc.MethodAIChatStream)),
		wire.WithStream(accountrpc.AIVisionStream, wireAIVisionStreamHandler(svc, stop), blobSyncAdmission(cfg, store, backendrpc.MethodAIVisionStream)),
	}
}

func visionReqFromRPC(req backendrpc.VisionRequest) AIVisionRequest {
	return AIVisionRequest{
		Model:        req.Model,
		SystemPrompt: req.SystemPrompt,
		UserText:     req.UserText,
		ImageURL:     req.ImageURL,
		Temperature:  req.Temperature,
		SchemaName:   req.SchemaName,
		Schema:       req.Schema,
	}
}

func completionToRPC(out AICompletion) backendrpc.Completion {
	return backendrpc.Completion{
		Content:      out.Content,
		Usage:        rpcUsage(out.Usage),
		ToolCalls:    rpcToolCalls(out.ToolCalls),
		FinishReason: out.FinishReason,
		Reasoning:    out.Reasoning,
	}
}

func wireAIChatStreamHandler(svc *AIService, stop *stopSignal) func(context.Context, backendrpc.ChatRequest, *rpc.StreamWriter[backendrpc.CompletionChunk]) error {
	return func(ctx context.Context, req backendrpc.ChatRequest, w *rpc.StreamWriter[backendrpc.CompletionChunk]) error {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return err
		}
		user, _ := AuthUserFromContext(ctx)
		release, limitErr := svc.acquireStream(user.ID)
		if limitErr != nil {
			return mapGRPCError(ctx, limitErr)
		}
		defer release()

		if isStopped(stop) {
			return errStopping()
		}
		streamCtx, end := untilStopped(ctx, stop)
		defer end()

		var (
			sendErr      error
			emittedDelta bool
		)
		completion, err := svc.ChatStream(streamCtx, AIChatRequest{
			Model:           req.Model,
			Messages:        aiMessages(req.Messages),
			Temperature:     req.Temperature,
			Tools:           aiTools(req.Tools),
			ReasoningEffort: req.ReasoningEffort,
		}, func(delta string) {
			if sendErr != nil || delta == "" {
				return
			}
			emittedDelta = true
			if sendErr = w.Send(backendrpc.CompletionChunk{Content: delta}); sendErr != nil {
				end()
			}
		})
		if isStopped(stop) {
			return errStopping()
		}
		if sendErr != nil {
			return sendErr
		}
		if err != nil {
			return mapGRPCError(ctx, err)
		}
		chunk := backendrpc.CompletionChunk{
			Usage:        rpcUsage(completion.Usage),
			ToolCalls:    rpcToolCalls(completion.ToolCalls),
			FinishReason: completion.FinishReason,
			Reasoning:    completion.Reasoning,
			Done:         true,
		}
		if !emittedDelta && completion.Content != "" {
			chunk.Content = completion.Content
		}
		return w.Send(chunk)
	}
}

func wireAIVisionStreamHandler(svc *AIService, stop *stopSignal) func(context.Context, backendrpc.VisionRequest, *rpc.StreamWriter[backendrpc.CompletionChunk]) error {
	return func(ctx context.Context, req backendrpc.VisionRequest, w *rpc.StreamWriter[backendrpc.CompletionChunk]) error {
		ctx, err := attachVerifiedAuthUser(ctx)
		if err != nil {
			return err
		}
		user, _ := AuthUserFromContext(ctx)
		release, limitErr := svc.acquireStream(user.ID)
		if limitErr != nil {
			return mapGRPCError(ctx, limitErr)
		}
		defer release()

		if isStopped(stop) {
			return errStopping()
		}
		streamCtx, end := untilStopped(ctx, stop)
		defer end()

		out, err := svc.Vision(streamCtx, visionReqFromRPC(req))
		if isStopped(stop) {
			return errStopping()
		}
		if err != nil {
			return mapGRPCError(ctx, err)
		}
		return w.Send(backendrpc.CompletionChunk{
			Content:      out.Content,
			Usage:        rpcUsage(out.Usage),
			FinishReason: out.FinishReason,
			Done:         true,
		})
	}
}

func isStopped(stop *stopSignal) bool {
	if stop == nil {
		return false
	}
	select {
	case <-stop.sent:
		return true
	default:
		return false
	}
}

// untilStopped is ctx until the server is about to stop. Wire ends it when the
// session of the caller does. The caller has to call the function it returns.
func untilStopped(ctx context.Context, stop *stopSignal) (context.Context, func()) {
	streamCtx, cancel := context.WithCancel(ctx)
	if stop != nil {
		go func() {
			select {
			case <-stop.sent:
				cancel()
			case <-streamCtx.Done():
			}
		}()
	}
	return streamCtx, cancel
}

// errStopping is what a stream says that ends because the server does.
func errStopping() error {
	return rpc.Error(http.StatusServiceUnavailable, "unavailable", "server is draining")
}
