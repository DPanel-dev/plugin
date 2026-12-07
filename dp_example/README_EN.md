# Configuration Display Example

A development example for checking how plugin configuration reaches a container and appears on its page.

## What you can verify

- **Basic input**: the title and theme color use text fields; the port and example number use numeric fields.
- **Selection**: choose one display mode and one or more tags.
- **Multiline text**: the message and appearance note are declared as `textarea`. The example service reads them as ordinary environment variables.
- **Configuration delivery**: the page calls the plugin service’s `/api/test` endpoint to show the environment values read at startup.

## Usage

1. Fill in the example configuration, including the display title and message. The default host port is **18080**; make sure it is available before running the example.
2. Deploy the example container and open its page. Compare the API response and displayed values with your configuration.
3. After changing the configuration, update and recreate the container, then refresh the page to check the result.

The example service provides both the page and the configuration API. Configuration values appear as text; theme color and display mode are sample values and do not change the page appearance.

The API returns the example environment values directly. Do not enter passwords, tokens, or other secrets.
