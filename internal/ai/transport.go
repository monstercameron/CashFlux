// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"strings"
	"syscall/js"
)

// noopCancel is returned when a request never started (e.g. a build error), so
// callers can always invoke the returned cancel safely.
func noopCancel() {}

// FetchModels GETs the available model list of the service using apiKey and returns
// the chat-capable model ids (via ChatModelIDs) through onResult, or a plain-English
// message through onError. Single-shot (no retry). Returns a cancel function that
// aborts the in-flight request and suppresses the callbacks.
func FetchModels(apiKey string, onResult func([]string), onError func(string)) func() {
	return fetchModels(apiKey, false, onResult, onError)
}

// TestKey asks for the models to see whether the service takes a key. A person presses a button for
// it, so it also works while AI is off.
func TestKey(apiKey string, onResult func([]string), onError func(string)) func() {
	return fetchModels(apiKey, true, onResult, onError)
}

func fetchModels(apiKey string, pressed bool, onResult func([]string), onError func(string)) func() {
	baseURL, refusal := admit(apiKey, pressed)
	if refusal != "" {
		onError(refusal)
		return noopCancel
	}
	controller := js.Global().Get("AbortController").New()
	headers := map[string]any{}
	if key := strings.TrimSpace(apiKey); key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	opts := map[string]any{
		"method":  "GET",
		"headers": headers,
		"signal":  controller.Get("signal"),
	}
	cancelled := false
	cancel := func() {
		if !cancelled {
			cancelled = true
			controller.Call("abort")
		}
	}
	var onResp, onText, onCatch js.Func
	release := func() { onResp.Release(); onText.Release(); onCatch.Release() }
	status := 0
	onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
		status = args[0].Get("status").Int()
		return args[0].Call("text")
	})
	onText = js.FuncOf(func(_ js.Value, args []js.Value) any {
		data := []byte(args[0].String())
		release()
		if cancelled {
			return nil
		}
		if status >= 400 {
			onError(ErrorMessage(status, data))
			return nil
		}
		ids, err := ChatModelIDs(data)
		if err != nil {
			onError("Couldn't read the model list from OpenAI.")
			return nil
		}
		onResult(ids)
		return nil
	})
	onCatch = js.FuncOf(func(_ js.Value, args []js.Value) any {
		release()
		if cancelled {
			return nil
		}
		onError("Couldn't reach OpenAI to load the model list.")
		return nil
	})
	js.Global().Call("fetch", baseURL+"/models", opts).
		Call("then", onResp).
		Call("then", onText).
		Call("catch", onCatch)
	return cancel
}

// SendChat posts a chat-completions request to the service using the user's apiKey,
// asynchronously. On success it calls onResult with the assistant's content and
// the call's token usage; on any failure (build, network, API, or empty response)
// it calls onError with a plain-English message. Exactly one of the callbacks
// runs. It returns a cancel function that aborts the in-flight request (and any
// pending retry); after cancel the callbacks won't fire. This is the only place
// that talks to the network; the request/response shaping is pure (ai.go).
func SendChat(apiKey, model string, messages []Message, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildRequest(model, messages, temperature)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(apiKey, body, parseContent(onResult, onError), onError)
}

// SendStructuredChat sends a schema-constrained chat request with model-aware
// options. The caller must strictly decode and validate the returned JSON.
func SendStructuredChat(apiKey, model string, messages []Message, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildStructuredRequestWithOptions(model, messages, opts, schemaName, schema)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(apiKey, body, parseContent(onResult, onError), onError)
}

// parseContent adapts a content+usage onResult to the raw-bytes onSuccess that
// postCompletions expects, parsing the assistant's text via ParseResponse.
func parseContent(onResult func(string, Usage), onError func(string)) func([]byte) {
	return func(data []byte) {
		content, err := ParseResponse(data)
		if err != nil {
			onError(err.Error())
			return
		}
		onResult(content, ParseUsage(data))
	}
}

// SendChatTools posts a chat-completions request that advertises the given tools,
// so the model may answer directly or ask to run one or more of them. reasoningEffort
// ("low"/"medium"/"high", or "" to omit) sets the thinking level for reasoning models.
// On success it calls onResult with the assistant's full Message (its content and/or
// tool_calls) and the call's token usage; the caller drives the tool loop. Same async
// contract as SendChat; returns a cancel function.
func SendChatTools(apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onResult func(Message, Usage), onError func(string)) func() {
	// Some reasoning models reject reasoning_effort when function tools are advertised
	// on /chat/completions (they'd need /v1/responses). Skip a known-incompatible model
	// upfront; otherwise try with the effort and, if OpenAI rejects it for that reason,
	// remember the model and retry once without it — so the chat never breaks over it.
	effort := reasoningEffort
	if effort != "" && EffortRejectedWithTools(model) {
		effort = ""
	}
	success := func(data []byte) {
		msg, _, _, err := ParseChat(data)
		if err != nil {
			onError(err.Error())
			return
		}
		onResult(msg, ParseUsage(data))
	}
	cancelled := false
	active := noopCancel
	cancel := func() {
		cancelled = true
		active()
	}
	var start func(eff string)
	start = func(eff string) {
		body, err := BuildToolRequest(model, messages, temperature, eff, tools)
		if err != nil {
			onError(err.Error())
			return
		}
		onErr := func(msg string) {
			if !cancelled && eff != "" && mentionsEffortUnsupported(msg) {
				noteEffortRejected(model)
				start("") // retry once without the effort
				return
			}
			onError(msg)
		}
		active = postCompletions(apiKey, body, success, onErr)
	}
	start(effort)
	return cancel
}

// SendVisionChat posts a multimodal chat-completions request (a system prompt, a
// user instruction, and one image as a data/URL) using a vision-capable model.
// Same async contract as SendChat; returns a cancel function.
func SendVisionChat(apiKey, model, systemPrompt, userText, imageURL string, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildVisionRequest(model, systemPrompt, userText, imageURL, temperature)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(apiKey, body, parseContent(onResult, onError), onError)
}

// SendStructuredVisionChat is SendVisionChat that additionally constrains the
// reply to the given JSON schema (structured outputs). The reply's content is a
// JSON string matching the schema — decode it with json.Unmarshal. Same async
// contract; returns a cancel function.
func SendStructuredVisionChat(apiKey, model, systemPrompt, userText, imageURL string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return SendStructuredVisionChatWithOptions(apiKey, model, systemPrompt, userText, imageURL, ChatOptions{Temperature: temperature, MaxCompletionTokens: DefaultStructuredMaxCompletionTokens}, schemaName, schema, onResult, onError)
}

// SendStructuredVisionChatWithOptions sends a strict-schema vision request using
// only options supported by the selected model.
func SendStructuredVisionChatWithOptions(apiKey, model, systemPrompt, userText, imageURL string, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildStructuredVisionRequestWithOptions(model, systemPrompt, userText, imageURL, opts, schemaName, schema)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(apiKey, body, parseContent(onResult, onError), onError)
}

// SendStructuredFileChat is SendStructuredVisionChat but attaches a document (PDF)
// to the user message instead of an image — the model reads the PDF's text and page
// images natively. Same async contract; returns a cancel function.
func SendStructuredFileChat(apiKey, model, systemPrompt, userText, filename, fileData string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return SendStructuredFileChatWithOptions(apiKey, model, systemPrompt, userText, filename, fileData, ChatOptions{Temperature: temperature, MaxCompletionTokens: DefaultStructuredMaxCompletionTokens}, schemaName, schema, onResult, onError)
}

// SendStructuredFileChatWithOptions sends a strict-schema file request using
// only options supported by the selected model.
func SendStructuredFileChatWithOptions(apiKey, model, systemPrompt, userText, filename, fileData string, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildStructuredFileRequestWithOptions(model, systemPrompt, userText, filename, fileData, opts, schemaName, schema)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(apiKey, body, parseContent(onResult, onError), onError)
}

// SendResponsesWebSearch posts a Responses API request (POST /responses) with the
// hosted web_search tool enabled. It is the wasm-only transport counterpart to
// BuildResponsesWebSearchRequest + ParseResponsesText (which live in the pure
// responses.go file so they can be tested natively).
//
// Same async contract as SendChat: exactly one of onResult / onError fires;
// the returned func() aborts the in-flight request. Retries follow the same
// IsRetryable / RetryDelayMS policy as postCompletions.
func SendResponsesWebSearch(apiKey, model, input string, onResult func(text string, u Usage), onError func(string)) func() {
	body, err := BuildResponsesWebSearchRequest(model, input)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postResponses(apiKey, body, func(data []byte) {
		text, usage, err := ParseResponsesText(data)
		if err != nil {
			onError(err.Error())
			return
		}
		onResult(text, usage)
	}, onError)
}

// SendResponsesChatTools posts a tool-calling turn to the Responses API (POST
// /responses). Its signature and callback contract match SendChatTools, so the
// assistant's tool loop uses it unchanged — but because Responses accepts
// reasoning.effort ALONGSIDE function tools (which /chat/completions rejects for the
// reasoning models), the thinking level works here for gpt-5.x / o-series. On success
// it calls onResult with the assistant's Message (content and/or tool_calls) and the
// token usage; the caller drives the tool loop. Returns a cancel function.
func SendResponsesChatTools(apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onResult func(Message, Usage), onError func(string)) func() {
	body, err := BuildResponsesToolRequest(model, messages, temperature, reasoningEffort, tools)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postResponses(apiKey, body, func(data []byte) {
		msg, usage, err := ParseResponsesChat(data)
		if err != nil {
			onError(err.Error())
			return
		}
		onResult(msg, usage)
	}, onError)
}

// postResponses is the low-level fetch helper for the Responses API endpoint
// (POST /responses). It mirrors postCompletions in structure — AbortController,
// retry-on-transient, js.Func lifecycle — but targets /responses instead of
// /chat/completions.
func postResponses(apiKey string, body []byte, onSuccess func([]byte), onError func(string)) func() {
	baseURL, refusal := admit(apiKey, false)
	if refusal != "" {
		onError(refusal)
		return noopCancel
	}

	controller := js.Global().Get("AbortController").New()
	opts := map[string]any{
		"method": "POST",
		"headers": map[string]any{
			"Authorization": "Bearer " + apiKey,
			"Content-Type":  "application/json",
		},
		"body":   string(body),
		"signal": controller.Get("signal"),
	}

	cancelled := false
	var pendingTimer js.Value
	timerSet := false
	cancel := func() {
		if cancelled {
			return
		}
		cancelled = true
		controller.Call("abort")
		if timerSet {
			js.Global().Call("clearTimeout", pendingTimer)
			timerSet = false
		}
	}

	var attempt func(n int)
	attempt = func(n int) {
		if cancelled {
			return
		}
		var onText, onResp, onCatch js.Func
		release := func() { onText.Release(); onResp.Release(); onCatch.Release() }

		retryOrFail := func(status int, msg string) {
			ms, ok := RetryDelayMS(n)
			if !IsRetryable(status) || !ok {
				onError(msg)
				return
			}
			var timer js.Func
			timer = js.FuncOf(func(js.Value, []js.Value) any {
				timer.Release()
				timerSet = false
				attempt(n + 1)
				return nil
			})
			pendingTimer = js.Global().Call("setTimeout", timer, ms)
			timerSet = true
		}

		status := 0
		onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
			status = args[0].Get("status").Int()
			return args[0].Call("text")
		})
		onText = js.FuncOf(func(_ js.Value, args []js.Value) any {
			data := []byte(args[0].String())
			release()
			if cancelled {
				return nil
			}
			switch {
			case status >= 400:
				retryOrFail(status, ErrorMessage(status, data))
			default:
				onSuccess(data)
			}
			return nil
		})
		onCatch = js.FuncOf(func(_ js.Value, args []js.Value) any {
			release()
			if cancelled {
				return nil
			}
			retryOrFail(0, "Couldn't reach OpenAI. Check your internet connection and try again.")
			return nil
		})

		js.Global().Call("fetch", baseURL+"/responses", opts).
			Call("then", onResp).
			Call("then", onText).
			Call("catch", onCatch)
	}
	attempt(0)
	return cancel
}

// postCompletions sends a prebuilt request body to the chat-completions endpoint
// and routes the parsed result (or a plain-English error) to the callbacks. It
// owns the fetch promise chain, releases its js.Funcs per attempt, and retries
// transient failures (429/5xx/network) with exponential backoff (see
// IsRetryable / RetryDelayMS), giving up with the last error after MaxRetries.
// It returns a cancel function: calling it aborts the in-flight fetch via an
// AbortController, clears any pending retry timer, and suppresses the callbacks.
func postCompletions(apiKey string, body []byte, onSuccess func([]byte), onError func(string)) func() {
	baseURL, refusal := admit(apiKey, false)
	if refusal != "" {
		onError(refusal)
		return noopCancel
	}

	cancelled := false
	var pendingTimer js.Value
	timerSet := false
	var timeoutTimer js.Value
	timeoutSet := false
	var controller js.Value
	cancel := func() {
		if cancelled {
			return
		}
		cancelled = true
		if !controller.IsUndefined() && !controller.IsNull() {
			controller.Call("abort")
		}
		if timerSet {
			js.Global().Call("clearTimeout", pendingTimer)
			timerSet = false
		}
		if timeoutSet {
			js.Global().Call("clearTimeout", timeoutTimer)
			timeoutSet = false
		}
	}

	var attempt func(n int)
	attempt = func(n int) {
		if cancelled {
			return
		}
		controller = js.Global().Get("AbortController").New()
		opts := map[string]any{
			"method":  "POST",
			"headers": map[string]any{"Authorization": "Bearer " + apiKey, "Content-Type": "application/json"},
			"body":    string(body), "signal": controller.Get("signal"),
		}
		var onText, onResp, onCatch js.Func
		release := func() { onText.Release(); onResp.Release(); onCatch.Release() }

		// retryOrFail schedules another attempt after a backoff when the failure is
		// transient and attempts remain; otherwise it reports msg.
		retryOrFail := func(status int, msg string) {
			ms, ok := RetryDelayMS(n)
			if !IsRetryable(status) || !ok {
				onError(msg)
				return
			}
			var timer js.Func
			timer = js.FuncOf(func(js.Value, []js.Value) any {
				timer.Release()
				timerSet = false
				attempt(n + 1)
				return nil
			})
			pendingTimer = js.Global().Call("setTimeout", timer, ms)
			timerSet = true
		}

		// status is captured from the response in onResp and read in onText.
		status := 0
		timedOut := false
		var timeoutFn js.Func
		timeoutFn = js.FuncOf(func(js.Value, []js.Value) any {
			timeoutFn.Release()
			timeoutSet = false
			if cancelled {
				return nil
			}
			timedOut = true
			controller.Call("abort")
			return nil
		})
		timeoutTimer = js.Global().Call("setTimeout", timeoutFn, 45000)
		timeoutSet = true
		onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
			status = args[0].Get("status").Int()
			return args[0].Call("text") // a promise resolving to the response body
		})
		onText = js.FuncOf(func(_ js.Value, args []js.Value) any {
			if timeoutSet {
				js.Global().Call("clearTimeout", timeoutTimer)
				timeoutSet = false
				timeoutFn.Release()
			}
			data := []byte(args[0].String())
			release()
			if cancelled {
				return nil
			}
			switch {
			case status >= 400:
				retryOrFail(status, ErrorMessage(status, data))
			default:
				onSuccess(data)
			}
			return nil
		})
		onCatch = js.FuncOf(func(_ js.Value, args []js.Value) any {
			// fetch rejects on network failure, a blocked cross-origin request, or an
			// abort; a cancelled request stays silent, otherwise treat as retryable.
			release()
			if cancelled {
				return nil
			}
			if timeoutSet {
				js.Global().Call("clearTimeout", timeoutTimer)
				timeoutSet = false
				timeoutFn.Release()
			}
			if timedOut {
				retryOrFail(0, "The AI request took too long. Please try again.")
				return nil
			}
			retryOrFail(0, "Couldn't reach OpenAI. Check your internet connection and try again.")
			return nil
		})

		js.Global().Call("fetch", baseURL+"/chat/completions", opts).
			Call("then", onResp).
			Call("then", onText).
			Call("catch", onCatch)
	}
	attempt(0)
	return cancel
}

// SendResponsesChatToolsStreaming is SendResponsesChatTools with the answer
// arriving as it is written (G2-C7). onDelta receives each fragment of text for
// live display; onResult still receives the authoritative message and usage from
// the stream's completed event, parsed by the same code the non-streaming path
// uses — so what the program acts on never comes from reassembled fragments.
//
// A stream that ends without a completed event is an error, not an answer: the
// visible text may look finished while the tool calls, token counts and finish
// reason never arrived, and acting on that half-state is worse than retrying.
func SendResponsesChatToolsStreaming(apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onDelta func(string), onResult func(Message, Usage), onError func(string)) func() {
	return SendAnswerStreaming(apiKey, model, messages, temperature, reasoningEffort, tools, 0, onDelta, onResult, onError)
}

// SendAnswerStreaming is SendResponsesChatToolsStreaming for an answer of at most longest tokens, with
// what the model thinks before it. 0 leaves that to the model.
func SendAnswerStreaming(apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, longest int, onDelta func(string), onResult func(Message, Usage), onError func(string)) func() {
	body, err := BuildStreamingResponsesToolRequest(model, messages, temperature, reasoningEffort, tools, longest)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	var dec StreamDecoder
	var final []byte
	var streamErr string
	return postResponsesStream(apiKey, body,
		func(chunk []byte) {
			for _, ev := range dec.Feed(chunk) {
				switch {
				case ev.Err != "":
					streamErr = ev.Err
				case ev.IsFinal():
					final = ev.Response
				case ev.IsDelta():
					onDelta(ev.TextDelta)
				}
			}
		},
		func() {
			if streamErr != "" {
				onError(streamErr)
				return
			}
			if len(final) == 0 {
				onError("The answer stopped part-way through. Try asking again.")
				return
			}
			msg, usage, err := ParseResponsesChat(final)
			if err != nil {
				onError(err.Error())
				return
			}
			onResult(msg, usage)
		}, onError)
}

// postResponsesStream POSTs to /responses and reads the response body as it
// arrives, handing each decoded chunk of bytes to onChunk and calling onDone when
// the body ends.
//
// It deliberately does NOT retry. The other helpers here retry transient failures,
// which is right for a request whose result is delivered once at the end — but a
// stream that fails halfway has already put text on the screen, and silently
// starting again would either duplicate that text or replace it with a different
// answer to the same question. A failed stream reports itself and lets the person
// decide.
func postResponsesStream(apiKey string, body []byte, onChunk func([]byte), onDone func(), onError func(string)) func() {
	baseURL, refusal := admit(apiKey, false)
	if refusal != "" {
		onError(refusal)
		return noopCancel
	}
	controller := js.Global().Get("AbortController").New()
	opts := map[string]any{
		"method": "POST",
		"headers": map[string]any{
			"Authorization": "Bearer " + apiKey,
			"Content-Type":  "application/json",
			"Accept":        "text/event-stream",
		},
		"body":   string(body),
		"signal": controller.Get("signal"),
	}

	cancelled := false
	cancel := func() {
		if cancelled {
			return
		}
		cancelled = true
		controller.Call("abort")
	}

	// Every js.Func allocated below is tracked so a cancelled or failed stream
	// releases them all — a leaked callback holds its closure (and the whole
	// conversation it captured) for the life of the page.
	var funcs []js.Func
	track := func(f js.Func) js.Func {
		funcs = append(funcs, f)
		return f
	}
	release := func() {
		for _, f := range funcs {
			f.Release()
		}
		funcs = nil
	}

	fail := func(msg string) {
		release()
		if !cancelled {
			onError(msg)
		}
	}

	status := 0
	var reader js.Value
	var pump func()

	onRead := track(js.FuncOf(func(_ js.Value, args []js.Value) any {
		if cancelled {
			release()
			return nil
		}
		res := args[0]
		if res.Get("done").Bool() {
			release()
			if !cancelled {
				onDone()
			}
			return nil
		}
		// The chunk is a Uint8Array; copy it into Go memory before it is reused.
		value := res.Get("value")
		buf := make([]byte, value.Get("length").Int())
		js.CopyBytesToGo(buf, value)
		onChunk(buf)
		pump()
		return nil
	}))
	onReadErr := track(js.FuncOf(func(js.Value, []js.Value) any {
		fail("The connection to OpenAI dropped part-way through the answer. Try asking again.")
		return nil
	}))
	pump = func() {
		if cancelled {
			release()
			return
		}
		reader.Call("read").Call("then", onRead).Call("catch", onReadErr)
	}

	// An error response is JSON, not a stream, so it is read whole and explained.
	onErrText := track(js.FuncOf(func(_ js.Value, args []js.Value) any {
		fail(ErrorMessage(status, []byte(args[0].String())))
		return nil
	}))
	onResp := track(js.FuncOf(func(_ js.Value, args []js.Value) any {
		if cancelled {
			release()
			return nil
		}
		resp := args[0]
		status = resp.Get("status").Int()
		if status >= 400 {
			resp.Call("text").Call("then", onErrText).Call("catch", onReadErr)
			return nil
		}
		bodyStream := resp.Get("body")
		if !bodyStream.Truthy() {
			// No readable body means this browser cannot stream; the caller falls
			// back rather than showing an empty answer.
			fail(errStreamUnsupported)
			return nil
		}
		reader = bodyStream.Call("getReader")
		pump()
		return nil
	}))
	onCatch := track(js.FuncOf(func(js.Value, []js.Value) any {
		fail("Couldn't reach OpenAI. Check your internet connection and try again.")
		return nil
	}))

	js.Global().Call("fetch", baseURL+"/responses", opts).
		Call("then", onResp).
		Call("catch", onCatch)
	return cancel
}
