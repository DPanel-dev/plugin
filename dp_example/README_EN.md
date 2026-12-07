# Configuration Display Example

[简体中文](README.md) | English

A development example for checking how plugin configuration reaches a container and appears on its page.

## What you can verify

- **Basic input**: text, multiline text, and numbers.
- **Selection**: a single display mode and multiple tags.
- **Grouped configuration**: appearance settings and contact groups with adjustable instance counts.
- **Configuration delivery**: the page requests `/api/test` and displays environment values read when the service starts, including the raw `CONTACTS` string.

## Usage

1. Fill in the example configuration, including the display title and message. The default host port is **18080**; make sure it is available before running the example.
2. Deploy the example container and open its page. Compare the API response and displayed values with your configuration.
3. After changing the configuration, update and recreate the container, then refresh the page to check the result.

The example service provides both the page and the configuration API. Configuration values appear as text; theme color and display mode are sample values and do not change the page appearance.

The API returns the example environment values directly. Do not enter passwords, tokens, or other secrets.
