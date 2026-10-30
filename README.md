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

`ParsedValue()` returns `nil` whenever the config resolves to "control", the config isn't a supported AI config, or the parser itself returns no payload — always check it before use.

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
