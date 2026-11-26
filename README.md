# Harness Configs SDK for Go

[![Go Report Card](https://goreportcard.com/badge/github.com/splitio/go-configs-client)](https://goreportcard.com/report/github.com/splitio/go-configs-client)

## Overview

The Harness Configs SDK is a Go library for serving **Configs** — standalone, versioned configuration objects that can be evaluated with or without targeting rules.

## Compatibility

Requires **Go version 1.21 or later**.

## Getting started

Below is a simple example that describes the instantiation and most basic usage of our SDK:

```go
package main

import (
    "fmt"
    "log"

    "github.com/splitio/go-configs-client/client"
    "github.com/splitio/go-configs-client/settings"
)

func main() {
    // Create configuration with defaults
    cfg := settings.Default()
    
    // Optionally customize settings
    cfg.TaskPeriods.PollingRate = 30 // Poll every 30 seconds
    cfg.LoggerConfig.LogLevel = 3    // Info level logging
    cfg.BlockUntilReady = 10         // Timeout for SDK ready
    
    // Instantiate the SDK
    cli, err := client.NewClient("YOUR_SDK_KEY", cfg)
    if err != nil {
        log.Fatalf("Failed to create client: %v", err)
    }
    defer cli.Destroy()

    // Wait for the SDK to be ready (uses cfg.BlockUntilReady timeout)
    err = cli.BlockUntilReady()
    if err != nil {
        log.Fatalf("Client failed to become ready: %v", err)
    }

    // Get a config without a target (returns the config's default variant)
    result := cli.GetConfig("my_config", nil, nil)
    fmt.Println("Variant:", result.Variant()) // e.g. "v1"
    fmt.Println("Value:", result.Value())     // e.g. map[prompt:Hello world temperature:0.5]

    // Get a config with a target (evaluates targeting rules for the given key and optional attributes)
    target := &client.Target{
        Key: client.Key{
            MatchingKey: "user-123",
        },
        Attributes: map[string]interface{}{
            "plan": "premium",
        },
    }
    
    resultForUser := cli.GetConfig("my_config", target, nil)
    fmt.Println("Variant:", resultForUser.Variant())
    fmt.Println("Value:", resultForUser.Value())
}
```

### Sync modes

`cfg.Advanced.SyncMode` controls how the SDK keeps its configuration up to date:

| Value | Constant | Behavior |
|---|---|---|
| `streaming` (default) | `settings.SyncModeStreaming` | Receives updates over a streaming (SSE) connection, falling back to polling if the stream is unavailable. |
| `polling` | `settings.SyncModePolling` | Fetches updates every `TaskPeriods.PollingRate` seconds. |
| `singleSync` | `settings.SyncModeSingleSync` | Fetches the configuration once at initialization and never syncs again. |

Use `singleSync` in scripts, workers and other short-lived processes that don't need a persistent connection or a polling loop:

```go
cfg := settings.Default()
cfg.Advanced.SyncMode = settings.SyncModeSingleSync

cli, err := client.NewClient("YOUR_SDK_KEY", cfg)
if err != nil {
    log.Fatalf("Failed to create client: %v", err)
}
defer cli.Destroy() // flushes any pending impressions and events

if err := cli.BlockUntilReady(); err != nil {
    log.Fatalf("Client failed to become ready: %v", err)
}
```

With `singleSync`:
- No streaming connection is opened and no polling runs. Configuration changes made after the initial fetch are not picked up until a new client is created.
- Impressions and track events are still reported every `TaskPeriods.PushRate` seconds, and any that are pending are flushed on `Destroy()`. Call `Destroy()` before your process exits.
- If the initial fetch fails and `Advanced.RetryEnabled` is `true` (the default), it is retried with backoff. Until a retry succeeds the SDK isn't ready, and evaluations return `control` (or the configured `Advanced.FallbackConfigs`). With `RetryEnabled` set to `false` the fetch isn't retried.
- `TaskPeriods.PollingRate` and `Advanced.StreamingURL` are ignored. `TaskPeriods.PushRate`, `Advanced.QueueSize`, `Advanced.EventsURL` and `Advanced.RetryEnabled` still apply.

`SyncMode` values are case-sensitive. An empty value means the default (`streaming`). An unknown value prints a warning and falls back to `streaming`, so check the spelling of `singleSync`. An invalid `Advanced.StreamingURL` only affects `streaming` mode, where it makes the SDK fall back to polling.

### AI Configs

`client.GetAiConfig` resolves a config the same way `GetConfig` does, but additionally runs its value through an `aiconfig.Parser[T]` so you get back a typed `*T` payload instead of a raw map. It's a package-level function that takes the client as its first argument, and `T` is inferred from the parser. The SDK ships a built-in parser, `aiconfig.LlmCallParserInstance`, for the common any-provider LLM-call shape:

```go
import "github.com/splitio/go-configs-client/aiconfig"

// Resolve with the built-in parser; ParsedValue() is a *aiconfig.LlmCall.
// (target is a *client.Target built the same way as in the GetConfig example above; pass nil to
// evaluate without targeting rules.)
aiResult := client.GetAiConfig(cli, "my_ai_config", aiconfig.LlmCallParserInstance, target, nil)
if llmCall := aiResult.ParsedValue(); llmCall != nil {
    fmt.Println("Model:", llmCall.Model)
    fmt.Println("System prompt:", llmCall.SystemPrompt)
}
```

`LlmCall` models the whole LLM-call schema:

```go
type LlmCall struct {
    Provider         string
    Model            string
    Effort           string
    Prompt           *Prompt        // System string; Messages []Message{Role, Content}
    Limits           *Limits        // MaxRunTokens, MaxSessionTokens, MaxSteps, FallbackResponse, Extra
    ModelParameters  map[string]any // passed to the provider as-is
    Tools            *Tools         // Allowed []string
    CustomProperties map[string]any // app-side values, never sent to the LLM
    // ...plus the five deprecated aliases below
}
```

Every field is optional: one the config doesn't set is `""` or `nil`, meaning your own default applies. A field whose value is of an unexpected type is unset too, which never affects its siblings. The parser never fails, so with the built-in parser a non-control variant always has a payload.

```go
if llmCall := aiResult.ParsedValue(); llmCall != nil {
    if llmCall.Prompt != nil {
        fmt.Println("System:", llmCall.Prompt.System)
        for _, message := range llmCall.Prompt.Messages {
            fmt.Printf("  %s: %s\n", message.Role, message.Content)
        }
    }
    if llmCall.Tools != nil {
        // A nil Tools doesn't restrict tools; a non-nil one with an empty Allowed allows none.
        fmt.Println("Allowed tools:", llmCall.Tools.Allowed)
    }
    if llmCall.Limits != nil && llmCall.Limits.MaxSteps != nil {
        fmt.Println("Max steps:", *llmCall.Limits.MaxSteps)
    }

    // Hand the parameters straight to your provider, under its own key names.
    response, err := provider.Call(llmCall.Model, llmCall.ModelParameters)
}
```

`guardrails` is the one section not exposed on the payload yet. It, and any provider-specific key the schema doesn't define, stays reachable through the raw value, which is always served through unchanged:

```go
if guardrails, ok := aiResult.Value()["guardrails"].(map[string]interface{}); ok {
    fmt.Println("Blocked response:", guardrails["blocked_response"])
}
```

#### Configs written before the current schema

Configs that predate the schema's `prompt` and `model_parameters` objects carry `system_prompt`, `user_prompt`, `temperature`, `max_tokens` and `top_p` flat at the top level. Those five fields are still on `LlmCall`, now **deprecated** — they'll be removed in the next breaking change — and each is an **alias** of its counterpart in the current schema:

| deprecated field | alias of |
| --- | --- |
| `SystemPrompt` | `Prompt.System` |
| `UserPrompt` | the content of `Prompt.Messages`' last entry with `Role: "user"` |
| `Temperature` | `ModelParameters["temperature"]` |
| `MaxTokens` | `ModelParameters["max_tokens"]` |
| `TopP` | `ModelParameters["top_p"]` |

Each pair is resolved once and both halves are populated, so the two always agree and you can read either. That means you can write code against the current schema only and old configs still work: a config carrying just `system_prompt` and `temperature` comes back with a populated `Prompt` and `ModelParameters`, and one carrying only the nested objects comes back with `SystemPrompt` and `Temperature` set.

Where a config carries both, the current schema wins — and it falls back to the legacy field when the current value is *invalid*, not just absent. So `"model_parameters": {"max_tokens": "oops"}` alongside a top-level `"max_tokens": 1024` yields `1024`, in `ModelParameters["max_tokens"]` as well as in `MaxTokens`.

Three details worth knowing:

- **`Prompt.Messages` is all-or-nothing.** One entry that isn't an object, or whose `role`/`content` isn't a string, discards the whole list rather than being skipped — a partially read conversation would silently send a different call. The legacy `user_prompt` then stands in for it as a single user message.
- **`MaxTokens` reads `max_tokens` only.** A provider that spells it differently, such as OpenAI's reasoning models with `max_completion_tokens`, leaves `MaxTokens` unset; the key is still carried in `ModelParameters`.
- **`ModelParameters` is a copy**, safe to modify, and the rewrites above never touch the config's raw value.

This matches the JavaScript SDK's `LlmCall`, so the two resolve both schemas identically.

You can also supply your own `aiconfig.Parser[T]` (or a plain function via `aiconfig.ParserFunc[T]`) to decode the config into any payload shape you need:

```go
type MyPayload struct {
    Greeting string
}

myParser := aiconfig.ParserFunc[MyPayload](func(source aiconfig.ParseSource) (*MyPayload, error) {
    greeting, _ := source.Value()["greeting"].(string)
    return &MyPayload{Greeting: greeting}, nil
})

customResult := client.GetAiConfig(cli, "my_ai_config", myParser, target, nil)
if payload := customResult.ParsedValue(); payload != nil {
    fmt.Println("Greeting:", payload.Greeting)
}
```

`ParsedValue()` returns `nil` whenever the config resolves to "control", the config isn't a supported AI config, or the parser itself returns no payload — always check it before use. A caller-supplied parser that returns an error or panics also yields `nil`; the SDK logs the reason at Warning level and leaves the variant and raw `Value()` untouched.

If you'd rather not pass the client as an argument, call `GetAiConfig` as a method on the client instead. It behaves the same, but since Go methods can't have type parameters, `ParsedValue()` returns an `any` that you recover with a type assertion. `aiconfig.LlmCallParserInstance` and `aiconfig.ParserFunc[T]` work with both forms; wrap any other `aiconfig.Parser[T]` with `aiconfig.Untyped`:

```go
aiResult := cli.GetAiConfig("my_ai_config", aiconfig.LlmCallParserInstance, target, nil)
if llmCall, ok := aiResult.ParsedValue().(*aiconfig.LlmCall); ok {
    fmt.Println("Model:", llmCall.Model)
}

customResult := cli.GetAiConfig("my_ai_config", myParser, target, nil)
if payload, ok := customResult.ParsedValue().(*MyPayload); ok {
    fmt.Println("Greeting:", payload.Greeting)
}
```

Please refer to [Go Configs SDK](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/go-configs-sdk/) to learn about all the functionality provided by our SDK and the configuration options available for tailoring it to your current application setup.

## Submitting issues

Please use the [issue tracker](https://github.com/splitio/go-configs-client/issues) to submit bug reports, feedback, and feature requests.

## Contributing

Please see [Contributors Guide](CONTRIBUTORS-GUIDE.md) to find all you need to submit a Pull Request (PR).

## License

Licensed under the Apache License, Version 2.0. See: [Apache License](https://www.apache.org/licenses/).

## About Split

Split is the leading Feature Delivery Platform for engineering teams that want to confidently deploy features as fast as they can develop them. Split's fine-grained management, real-time monitoring, and data-driven experimentation ensure that new features will improve the customer experience without breaking or degrading performance. Companies like Twilio, Salesforce, GoDaddy and WePay trust Split to power their feature delivery.

To learn more about Split, contact hello@split.io, or get started with feature flags for free at https://www.split.io/signup.

Split has built and maintains SDKs for:

* .NET [Github](https://github.com/splitio/dotnet-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/net-sdk/)
* Android [Github](https://github.com/splitio/android-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/android-sdk/)
* Angular [Github](https://github.com/splitio/angular-sdk-plugin) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/angular-utilities/)
* Elixir thin-client [Github](https://github.com/splitio/elixir-thin-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/elixir-thin-client-sdk/)
* Flutter [Github](https://github.com/splitio/flutter-sdk-plugin) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/flutter-plugin/)
* GO [Github](https://github.com/splitio/go-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/go-sdk/)
* iOS [Github](https://github.com/splitio/ios-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/ios-sdk/)
* Java [Github](https://github.com/splitio/java-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/java-sdk/)
* JavaScript [Github](https://github.com/splitio/javascript-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/javascript-sdk/)
* JavaScript for Browser [Github](https://github.com/splitio/javascript-browser-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/browser-sdk/)
* Node.js [Github](https://github.com/splitio/javascript-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/nodejs-sdk/)
* PHP [Github](https://github.com/splitio/php-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/php-sdk/)
* PHP thin-client [Github](https://github.com/splitio/php-thin-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/php-thin-client-sdk/)
* Python [Github](https://github.com/splitio/python-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/python-sdk/)
* React [Github](https://github.com/splitio/react-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/react-sdk/)
* React Native [Github](https://github.com/splitio/react-native-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/react-native-sdk/)
* Redux [Github](https://github.com/splitio/redux-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/client-side-sdks/redux-sdk/)
* Ruby [Github](https://github.com/splitio/ruby-client) [Docs](https://developer.harness.io/docs/feature-management-experimentation/sdks-and-infrastructure/server-side-sdks/ruby-sdk/)

For a comprehensive list of open source projects visit our [Github page](https://github.com/splitio?utf8=%E2%9C%93&query=%20only%3Apublic%20).

**Learn more about Split:**

Visit [split.io/product](https://www.split.io/product) for an overview of Split, or visit our documentation at [help.split.io](https://help.split.io) for more detailed information.
