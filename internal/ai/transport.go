// SPDX-License-Identifier: MIT

//go:build js && wasm

package ai

import (
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/aiprovider"
)

// noopCancel is returned when a request never started (e.g. a build error), so
// callers can always invoke the returned cancel safely.
func noopCancel() {}

// FetchModels GETs the available model list of the service using apiKey and returns
// the chat-capable model ids (via ChatModelIDs) through onResult, or a plain-English
// message through onError. Single-shot (no retry). Returns a cancel function that
// aborts the in-flight request and suppresses the callbacks.
func FetchModels(agreed aiprovider.Service, apiKey string, onResult func([]string), onError func(string)) func() {
	p, why := enter(apiKey, agreed)
	if why.refused() {
		onError(why.Message)
		return noopCancel
	}
	return p.models(apiKey, onResult, told(onError))
}

// TryKey asks the service at an address for its models, to see whether it takes a key. It is how AI is
// switched on: the page names the address before the person does that, and AI stays off when the key is
// refused. So it is the one request that is made while AI is off, and nothing else may use it. agreed is the
// service at the address that the page named, and relay is that of Route.
func TryKey(agreed aiprovider.Service, address, relay, apiKey string, onResult func([]string), onError func(Failure)) func() {
	address, err := aiprovider.Address(address)
	if err != nil {
		onError(notSent(refusedAddress))
		return noopCancel
	}
	if agreed == "" || agreed != aiprovider.ServiceAt(address, relay != "") {
		onError(notSent(refusedService))
		return noopCancel
	}
	return pass{address: address, relay: relay, holds: func() bool { return true }}.models(apiKey, onResult, onError)
}

func (p pass) models(apiKey string, onResult func([]string), onError func(Failure)) func() {
	return p.send(query{method: "GET", path: "/models", key: apiKey, once: true}, func(data []byte) {
		ids, err := ChatModelIDs(data)
		if err != nil {
			onError(Failure{Message: "Couldn't read the model list from " + ServiceName(p.address) + "."})
			return
		}
		onResult(ids)
	}, onError)
}

// SendChat posts a chat-completions request to the service using the user's apiKey,
// asynchronously. On success it calls onResult with the assistant's content and
// the call's token usage; on any failure (build, network, API, or empty response)
// it calls onError with a plain-English message. Exactly one of the callbacks
// runs. It returns a cancel function that aborts the in-flight request (and any
// pending retry); after cancel the callbacks won't fire. This is the only place
// that talks to the network; the request/response shaping is pure (ai.go).
func SendChat(agreed aiprovider.Service, apiKey, model string, messages []Message, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildRequest(model, messages, temperature)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(agreed, apiKey, body, parseContent(onResult, told(onError)), told(onError))
}

// SendStructuredChat sends a schema-constrained chat request with model-aware
// options. The caller must strictly decode and validate the returned JSON.
func SendStructuredChat(agreed aiprovider.Service, apiKey, model string, messages []Message, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return AskStructured(agreed, apiKey, model, messages, opts, schemaName, schema, onResult, told(onError))
}

// AskStructured is SendStructuredChat that says why it failed.
func AskStructured(agreed aiprovider.Service, apiKey, model string, messages []Message, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(Failure)) func() {
	body, err := BuildStructuredRequestWithOptions(model, messages, opts, schemaName, schema)
	if err != nil {
		onError(unread(err))
		return noopCancel
	}
	return post(agreed, completion(apiKey, body, opts.Within), parseWhole(onResult, onError), onError)
}

// parseContent adapts a content+usage onResult to the raw-bytes onSuccess that
// postCompletions expects, parsing the assistant's text via ParseResponse.
func parseContent(onResult func(string, Usage), onError func(Failure)) func([]byte) {
	return func(data []byte) {
		content, err := ParseResponse(data)
		if err != nil {
			onError(unread(err))
			return
		}
		onResult(content, ParseUsage(data))
	}
}

// parseWhole is parseContent for an answer that has to follow a schema. One that broke off is of no use then,
// and says so.
func parseWhole(onResult func(string, Usage), onError func(Failure)) func([]byte) {
	read := parseContent(onResult, onError)
	return func(data []byte) {
		if CutOff(data) {
			onError(Failure{Cause: CauseCut, Message: "The answer is longer than the service can give at once."})
			return
		}
		read(data)
	}
}

// SendChatTools posts a chat-completions request that advertises the given tools,
// so the model may answer directly or ask to run one or more of them. reasoningEffort
// ("low"/"medium"/"high", or "" to omit) sets the thinking level for reasoning models.
// On success it calls onResult with the assistant's full Message (its content and/or
// tool_calls) and the call's token usage; the caller drives the tool loop. Same async
// contract as SendChat; returns a cancel function.
func SendChatTools(agreed aiprovider.Service, apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onResult func(Message, Usage), onError func(string)) func() {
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
		active = postCompletions(agreed, apiKey, body, success, told(onErr))
	}
	start(effort)
	return cancel
}

// SendVisionChat posts a multimodal chat-completions request (a system prompt, a
// user instruction, and one image as a data/URL) using a vision-capable model.
// Same async contract as SendChat; returns a cancel function.
func SendVisionChat(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, imageURL string, temperature float64, onResult func(string, Usage), onError func(string)) func() {
	body, err := BuildVisionRequest(model, systemPrompt, userText, imageURL, temperature)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postCompletions(agreed, apiKey, body, parseContent(onResult, told(onError)), told(onError))
}

// SendStructuredVisionChat is SendVisionChat that additionally constrains the
// reply to the given JSON schema (structured outputs). The reply's content is a
// JSON string matching the schema — decode it with json.Unmarshal. Same async
// contract; returns a cancel function.
func SendStructuredVisionChat(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, imageURL string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return SendStructuredVisionChatWithOptions(agreed, apiKey, model, systemPrompt, userText, imageURL, ChatOptions{Temperature: temperature, MaxCompletionTokens: DefaultStructuredMaxCompletionTokens}, schemaName, schema, onResult, onError)
}

// SendStructuredVisionChatWithOptions sends a strict-schema vision request using
// only options supported by the selected model.
func SendStructuredVisionChatWithOptions(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, imageURL string, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return AskAboutPicture(agreed, apiKey, model, systemPrompt, userText, imageURL, opts, schemaName, schema, onResult, told(onError))
}

// AskAboutPicture is SendStructuredVisionChatWithOptions that says why it failed.
func AskAboutPicture(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, imageURL string, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(Failure)) func() {
	body, err := BuildStructuredVisionRequestWithOptions(model, systemPrompt, userText, imageURL, opts, schemaName, schema)
	if err != nil {
		onError(unread(err))
		return noopCancel
	}
	return post(agreed, completion(apiKey, body, opts.Within), parseWhole(onResult, onError), onError)
}

// SendStructuredFileChat is SendStructuredVisionChat but attaches a document (PDF)
// to the user message instead of an image — the model reads the PDF's text and page
// images natively. Same async contract; returns a cancel function.
func SendStructuredFileChat(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, filename, fileData string, temperature float64, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return SendStructuredFileChatWithOptions(agreed, apiKey, model, systemPrompt, userText, filename, fileData, ChatOptions{Temperature: temperature, MaxCompletionTokens: DefaultStructuredMaxCompletionTokens}, schemaName, schema, onResult, onError)
}

// SendStructuredFileChatWithOptions sends a strict-schema file request using
// only options supported by the selected model.
func SendStructuredFileChatWithOptions(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, filename, fileData string, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(string)) func() {
	return AskAboutFile(agreed, apiKey, model, systemPrompt, userText, filename, fileData, opts, schemaName, schema, onResult, told(onError))
}

// AskAboutFile is SendStructuredFileChatWithOptions that says why it failed.
func AskAboutFile(agreed aiprovider.Service, apiKey, model, systemPrompt, userText, filename, fileData string, opts ChatOptions, schemaName string, schema []byte, onResult func(string, Usage), onError func(Failure)) func() {
	body, err := BuildStructuredFileRequestWithOptions(model, systemPrompt, userText, filename, fileData, opts, schemaName, schema)
	if err != nil {
		onError(unread(err))
		return noopCancel
	}
	return post(agreed, completion(apiKey, body, opts.Within), parseWhole(onResult, onError), onError)
}

// SendResponsesWebSearch posts a Responses API request (POST /responses) with the
// hosted web_search tool enabled. It is the wasm-only transport counterpart to
// BuildResponsesWebSearchRequest + ParseResponsesText (which live in the pure
// responses.go file so they can be tested natively).
//
// Same async contract as SendChat: exactly one of onResult / onError fires;
// the returned func() aborts the in-flight request. Retries follow the same
// IsRetryable / RetryDelayMS policy as postCompletions.
func SendResponsesWebSearch(agreed aiprovider.Service, apiKey, model, input string, onResult func(text string, u Usage), onError func(string)) func() {
	return Search(agreed, apiKey, model, input, onResult, told(onError))
}

// Search is SendResponsesWebSearch that says why it failed.
func Search(agreed aiprovider.Service, apiKey, model, input string, onResult func(text string, u Usage), onError func(Failure)) func() {
	body, err := BuildResponsesWebSearchRequest(model, input)
	if err != nil {
		onError(unread(err))
		return noopCancel
	}
	return postResponses(agreed, apiKey, body, func(data []byte) {
		text, usage, err := ParseResponsesText(data)
		if err != nil {
			onError(unread(err))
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
func SendResponsesChatTools(agreed aiprovider.Service, apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onResult func(Message, Usage), onError func(string)) func() {
	body, err := BuildResponsesToolRequest(model, messages, temperature, reasoningEffort, tools)
	if err != nil {
		onError(err.Error())
		return noopCancel
	}
	return postResponses(agreed, apiKey, body, func(data []byte) {
		msg, usage, err := ParseResponsesChat(data)
		if err != nil {
			onError(err.Error())
			return
		}
		onResult(msg, usage)
	}, told(onError))
}

// postResponses sends a body to /responses. A model may think for minutes before it answers there, so
// nothing but the caller ends the wait.
func postResponses(agreed aiprovider.Service, apiKey string, body []byte, onSuccess func([]byte), onError func(Failure)) func() {
	return post(agreed, query{path: "/responses", key: apiKey, body: body}, onSuccess, onError)
}

const completions = "/chat/completions"

// postCompletions sends a body to /chat/completions. Each attempt has 45 seconds.
func postCompletions(agreed aiprovider.Service, apiKey string, body []byte, onSuccess func([]byte), onError func(Failure)) func() {
	return post(agreed, completion(apiKey, body, 0), onSuccess, onError)
}

// completion is a request to /chat/completions. within is that of ChatOptions.
func completion(apiKey string, body []byte, within time.Duration) query {
	if within > 0 {
		return query{path: completions, key: apiKey, body: body, within: within, once: true}
	}
	return query{path: completions, key: apiKey, body: body, within: 45 * time.Second}
}

func post(agreed aiprovider.Service, q query, onSuccess func([]byte), onError func(Failure)) func() {
	model := modelOf(q.body)
	p, why := enter(q.key, agreed)
	var finish finishPaid
	p, why, finish = paidFor(p, why, model)
	if why.refused() {
		onError(why)
		return noopCancel
	}
	q.method = "POST"
	if q.path == completions {
		q.body = NotKept(p.address, q.body)
	}
	return p.send(q, func(data []byte) {
		finish(usageOf(q.path, data), true, true)
		onSuccess(data)
	}, func(why Failure) {
		finish(Usage{}, !why.Free(), false)
		onError(why)
	})
}

func usageOf(path string, data []byte) Usage {
	if path == completions {
		return ParseUsage(data)
	}
	_, u, err := ParseResponsesChat(data)
	if err == nil {
		return u
	}
	_, u, err = ParseResponsesText(data)
	if err == nil {
		return u
	}
	return Usage{}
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
func SendResponsesChatToolsStreaming(agreed aiprovider.Service, apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, onDelta func(string), onResult func(Message, Usage), onError func(string)) func() {
	return SendAnswerStreaming(agreed, apiKey, model, messages, temperature, reasoningEffort, tools, 0, onDelta, onResult, told(onError))
}

// SendAnswerStreaming is SendResponsesChatToolsStreaming for an answer of at most longest tokens, with
// what the model thinks before it, that says why it failed. 0 leaves the length to the model.
func SendAnswerStreaming(agreed aiprovider.Service, apiKey, model string, messages []Message, temperature float64, reasoningEffort string, tools []Tool, longest int, onDelta func(string), onResult func(Message, Usage), onError func(Failure)) func() {
	body, err := BuildStreamingResponsesToolRequest(model, messages, temperature, reasoningEffort, tools, longest)
	if err != nil {
		onError(unread(err))
		return noopCancel
	}
	var dec StreamDecoder
	var final []byte
	var streamErr string
	var finishStream finishPaid = noopFinishPaid
	return postResponsesStream(agreed, apiKey, body,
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
				finishStream(Usage{}, true, false)
				onError(Failure{Message: streamErr})
				return
			}
			if len(final) == 0 {
				finishStream(Usage{}, true, false)
				onError(Failure{Message: "The answer stopped part-way through. Try asking again."})
				return
			}
			msg, usage, err := ParseResponsesChat(final)
			if err != nil {
				finishStream(Usage{}, true, false)
				onError(unread(err))
				return
			}
			finishStream(usage, true, true)
			onResult(msg, usage)
		}, onError, func(f finishPaid) { finishStream = f })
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
func postResponsesStream(agreed aiprovider.Service, apiKey string, body []byte, onChunk func([]byte), onDone func(), onError func(Failure), setFinish func(finishPaid)) func() {
	p, why := enter(apiKey, agreed)
	var finishPaidCall finishPaid
	p, why, finishPaidCall = paidFor(p, why, modelOf(body))
	if why.refused() {
		onError(why)
		return noopCancel
	}
	if setFinish != nil {
		setFinish(finishPaidCall)
	}
	controller := js.Global().Get("AbortController").New()
	opts := options("POST", apiKey, body)
	opts["headers"].(map[string]any)["Accept"] = "text/event-stream"
	opts["signal"] = controller.Get("signal")

	// over is set once the caller has its answer or its error, or wants none any more.
	over := false
	leave := noopCancel
	finish := func(tell func()) {
		if over {
			return
		}
		over = true
		leave()
		tell()
	}
	cancel := func() {
		finishPaidCall(Usage{}, true, false)
		finish(func() { controller.Call("abort") })
	}

	// Every js.Func allocated below is tracked so a stream that is over releases
	// them all — a leaked callback holds its closure (and the whole conversation it
	// captured) for the life of the page. Each step of the promise ends in one of
	// them, so an aborted stream gets here too.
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

	fail := func(why Failure) {
		finishPaidCall(Usage{}, !why.Free(), false)
		release()
		finish(func() { onError(why) })
	}

	status := 0
	var reader js.Value
	var pump func()

	onRead := track(js.FuncOf(func(_ js.Value, args []js.Value) any {
		if over {
			release()
			return nil
		}
		res := args[0]
		if res.Get("done").Bool() {
			release()
			finish(onDone)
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
		fail(Failure{Message: "The connection to " + ServiceName(p.address) + " dropped part-way through the answer. Try asking again."})
		return nil
	}))
	pump = func() {
		if over {
			release()
			return
		}
		reader.Call("read").Call("then", onRead).Call("catch", onReadErr)
	}

	// An error response is JSON, not a stream, so it is read whole and explained.
	onErrText := track(js.FuncOf(func(_ js.Value, args []js.Value) any {
		fail(answered(p.address, status, []byte(args[0].String())))
		return nil
	}))
	onResp := track(js.FuncOf(func(_ js.Value, args []js.Value) any {
		if over {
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
			fail(Failure{Message: errStreamUnsupported})
			return nil
		}
		reader = bodyStream.Call("getReader")
		pump()
		return nil
	}))
	onCatch := track(js.FuncOf(func(js.Value, []js.Value) any {
		fail(unreachable(p.address))
		return nil
	}))

	js.Global().Call("fetch", p.to()+"/responses", opts).
		Call("then", onResp).
		Call("catch", onCatch)
	leave = p.watch(func() {
		finish(func() {
			controller.Call("abort")
			onError(changed)
		})
	})
	return cancel
}
