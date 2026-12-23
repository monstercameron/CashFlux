// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/rpcworker"
)

// FetchProxyModels lists the models allowed by the authenticated server. The
// browser never contacts the provider or reads a provider key on this route.
func FetchProxyModels(endpoint, token string, onResult func([]string), onError func(string)) func() {
	allowed, why := enterServer()
	if why.refused() {
		onError(why.Message)
		return noopCancel
	}
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	token = strings.TrimSpace(token)
	if endpoint == "" || token == "" {
		onError("Sign in to this server to see its AI models.")
		return noopCancel
	}
	ctx, cancelContext := context.WithTimeout(context.Background(), 10*time.Second)
	cancelled := false
	leave := allowed.watch(func() {
		if !cancelled {
			cancelled = true
			cancelContext()
			onError(changed.Message)
		}
	})
	go func() {
		defer leave()
		defer cancelContext()
		client := rpcworker.Default()
		if client == nil {
			var err error
			client, err = rpcworker.StartDefault()
			if err != nil {
				if !cancelled {
					onError("Couldn't start the server connection.")
				}
				return
			}
		}
		var response backendrpc.ListModelsResponse
		err := client.Invoke(ctx, endpoint, token, backendrpc.MethodAIListModels, backendrpc.ListModelsRequest{}, &response)
		if cancelled {
			return
		}
		if err != nil {
			onError("Couldn't load this server's AI models.")
			return
		}
		onResult(response.Models)
	}()
	return func() {
		cancelled = true
		cancelContext()
	}
}

// SendProxyChat asks the backend proxy for a plain answer — no tools. Callers that
// want the model to be able to call tools use SendProxyChatTools.
func SendProxyChat(endpoint, token, model string, messages []Message, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	return AskProxy(endpoint, token, model, messages, temperature, onResult, told(onError))
}

// AskProxy is SendProxyChat that says why it failed.
func AskProxy(endpoint, token, model string, messages []Message, temperature float64, onResult func(string, Usage), onError func(Failure)) func() {
	return SendProxyAnswerStreaming(endpoint, token, model, messages, temperature, "", nil, nil,
		func(msg Message, u Usage) { onResult(msg.Content, u) }, onError)
}

// SendProxyChatTools runs one turn through the backend proxy with tools advertised,
// handing back the model's whole message — its text, or the tool calls it wants run.
// This is the parity fix for the server path: a household on the shared server key
// gets the same tool-using assistant as one on a direct key, instead of a quietly
// weaker one that could only answer from whatever context was injected.
func SendProxyChatTools(endpoint, token, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onResult func(Message, Usage), onError func(string)) func() {
	return SendProxyChatToolsStreaming(endpoint, token, model, messages, temperature, reasoningEffort, tools, nil, onResult, onError)
}

// SendProxyChatToolsStreaming is SendProxyChatTools with the answer surfaced as it
// arrives: onDelta receives each fragment the server forwards. onDelta may be nil
// for a caller that only wants the finished answer.
func SendProxyChatToolsStreaming(endpoint, token, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onDelta func(string), onResult func(Message, Usage), onError func(string)) func() {
	return SendProxyAnswerStreaming(endpoint, token, model, messages, temperature, reasoningEffort, tools, onDelta, onResult, told(onError))
}

// SendProxyAnswerStreaming is SendProxyChatToolsStreaming that says why it failed.
func SendProxyAnswerStreaming(endpoint, token, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onDelta func(string), onResult func(Message, Usage), onError func(Failure)) func() {
	return invokeProxyCompletionStreamDelta(endpoint, token, backendrpc.MethodAIChatStream, backendrpc.ChatRequest{
		Model:           model,
		Messages:        rpcMessages(messages),
		Temperature:     temperature,
		Tools:           rpcTools(tools),
		ReasoningEffort: reasoningEffort,
	}, onDelta, onResult, onError)
}

func SendProxyStructuredVisionChat(endpoint, token, model, systemPrompt, userText, imageURL string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return AskProxyAboutPicture(endpoint, token, model, systemPrompt, userText, imageURL, temperature, schemaName, schema, onResult, told(onError))
}

// AskProxyAboutPicture is SendProxyStructuredVisionChat that says why it failed.
func AskProxyAboutPicture(endpoint, token, model, systemPrompt, userText, imageURL string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(Failure)) func() {
	if ReasoningModel(model) {
		temperature = 0
	}
	toText := func(msg Message, u Usage) { onResult(msg.Content, u) }
	return invokeProxyCompletionStream(endpoint, token, backendrpc.MethodAIVisionStream, backendrpc.VisionRequest{
		Model:        strings.TrimSpace(model),
		SystemPrompt: systemPrompt,
		UserText:     userText,
		ImageURL:     imageURL,
		Temperature:  temperature,
		SchemaName:   strings.TrimSpace(schemaName),
		Schema:       schema,
	}, toText, onError)
}

func rpcMessages(messages []Message) []backendrpc.Message {
	out := make([]backendrpc.Message, 0, len(messages))
	for _, msg := range messages {
		out = append(out, backendrpc.Message{
			Role:       msg.Role,
			Content:    msg.Content,
			ToolCalls:  rpcToolCalls(msg.ToolCalls),
			ToolCallID: msg.ToolCallID,
			Name:       msg.Name,
			// The reasoning items that produced a tool call have to travel with it:
			// the Responses API rejects a turn that echoes the call without them.
			Reasoning: msg.ReasoningRaw,
		})
	}
	return out
}

func rpcTools(tools []Tool) []backendrpc.Tool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]backendrpc.Tool, 0, len(tools))
	for _, tool := range tools {
		out = append(out, backendrpc.Tool{
			Type: tool.Type,
			Function: backendrpc.FunctionDef{
				Name:        tool.Function.Name,
				Description: tool.Function.Description,
				Parameters:  tool.Function.Parameters,
			},
		})
	}
	return out
}

func rpcToolCalls(calls []ToolCall) []backendrpc.ToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]backendrpc.ToolCall, 0, len(calls))
	for _, call := range calls {
		out = append(out, backendrpc.ToolCall{
			ID:       call.ID,
			Type:     call.Type,
			Function: backendrpc.FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments},
		})
	}
	return out
}

func toolCallsFromRPC(calls []backendrpc.ToolCall) []ToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]ToolCall, 0, len(calls))
	for _, call := range calls {
		out = append(out, ToolCall{
			ID:       call.ID,
			Type:     call.Type,
			Function: FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments},
		})
	}
	return out
}

func rpcUsage(usage backendrpc.Usage) Usage {
	return Usage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		TotalTokens:      usage.TotalTokens,
	}
}

func invokeProxyCompletionStream(endpoint, token, method string, req any, onResult func(Message, Usage), onError func(Failure)) func() {
	return invokeProxyCompletionStreamDelta(endpoint, token, method, req, nil, onResult, onError)
}

func invokeProxyCompletionStreamDelta(endpoint, token, method string, req any, onDelta func(string), onResult func(Message, Usage), onError func(Failure)) func() {
	allowed, why := enterServer()
	if why.refused() {
		onError(why)
		return noopCancel
	}
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	token = strings.TrimSpace(token)
	if endpoint == "" || token == "" {
		onError(notSent("Backend URL and token are required."))
		return noopCancel
	}
	cancelled := false
	ctx, cancelContext := context.WithTimeout(context.Background(), 45*time.Second)
	cancel := func() {
		if cancelled {
			return
		}
		cancelled = true
		cancelContext()
	}
	leave := allowed.watch(func() {
		if !cancelled {
			cancel()
			onError(changed)
		}
	})
	go func() {
		defer leave()
		defer cancelContext()
		client := rpcworker.Default()
		if client == nil {
			var err error
			client, err = rpcworker.StartDefault()
			if err != nil {
				if !cancelled {
					onError(Failure{CauseNotReached, "Couldn't start the backend service worker."})
				}
				return
			}
		}
		stream, err := client.OpenServerStream(ctx, endpoint, token, method, req)
		if err != nil {
			if !cancelled {
				if errors.Is(err, context.DeadlineExceeded) {
					onError(Failure{Message: "The AI request took too long. Please try again."})
				} else {
					onError(Failure{CauseNotReached, "Couldn't reach the backend server."})
				}
			}
			return
		}
		defer stream.Cancel()
		var content strings.Builder
		var usage backendrpc.Usage
		var toolCalls []backendrpc.ToolCall
		var reasoning []json.RawMessage
		var finish string
		// A turn that only asks for tools carries no text, so "finished with nothing"
		// is a real answer here rather than a failure — the caller decides what to do
		// with an empty message that has tool calls attached.
		finished := func() {
			onResult(Message{
				Role:         RoleAssistant,
				Content:      content.String(),
				ToolCalls:    toolCallsFromRPC(toolCalls),
				ReasoningRaw: reasoning,
			}, rpcUsage(usage))
		}
		for {
			var chunk backendrpc.CompletionChunk
			err := stream.Recv(&chunk)
			if cancelled {
				return
			}
			if err == io.EOF {
				finished()
				return
			}
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					onError(Failure{Message: "The AI request took too long. Please try again."})
				} else {
					reportProxyError(err, onError)
				}
				return
			}
			content.WriteString(chunk.Content)
			// Each intermediate chunk is a fragment of the answer being written.
			// The terminal chunk carries the accounting and repeats no text, so
			// forwarding its (empty) content would be a no-op either way.
			if onDelta != nil && chunk.Content != "" && !chunk.Done {
				onDelta(chunk.Content)
			}
			if len(chunk.ToolCalls) > 0 {
				toolCalls = append(toolCalls, chunk.ToolCalls...)
			}
			if len(chunk.Reasoning) > 0 {
				reasoning = append(reasoning, chunk.Reasoning...)
			}
			if chunk.FinishReason != "" {
				finish = chunk.FinishReason
			}
			if chunk.Usage.TotalTokens != 0 || chunk.Usage.PromptTokens != 0 || chunk.Usage.CompletionTokens != 0 {
				usage = chunk.Usage
			}
			if chunk.Done {
				if content.Len() == 0 && len(toolCalls) == 0 {
					// The server refuses empty completions, so reaching here means a
					// stream ended without ever carrying an answer. Say why rather than
					// handing the screen a blank bubble.
					onError(Failure{Message: EmptyReplyMessage(finish)})
					return
				}
				finished()
				return
			}
		}
	}()
	return cancel
}

func reportProxyError(err error, onError func(Failure)) {
	var rpcErr *rpcprotocol.Error
	if errors.As(err, &rpcErr) && strings.TrimSpace(rpcErr.Message) != "" {
		why := Failure{Message: rpcErr.Message}
		if limit := limitMessage(rpcErr.Message, time.Now()); limit != "" {
			why.Message = limit
		}
		if rpcprotocol.IsCode(err, "Unavailable") {
			why.Cause = CauseBusy // the service of the server, because the server itself was reached
		}
		onError(why)
		return
	}
	onError(unread(err))
}
