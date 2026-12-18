import process from "node:process";
import { readFileSync } from "node:fs";

import { startMockLlmServer } from "@deepseek-ai/dsh-llm-mock-server";

const portIndex = process.argv.indexOf("--port");
const port = portIndex >= 0 ? Number(process.argv[portIndex + 1]) : 18080;
const sequenceIndex = process.argv.indexOf("--sequence");
const sequenceText = sequenceIndex >= 0 ? process.argv[sequenceIndex + 1] : "success";
const sequence = sequenceText.split(",").map((value) => value.trim());
const successTextIndex = process.argv.indexOf("--success-text");
const successTextFileIndex = process.argv.indexOf("--success-text-file");
const successText =
  successTextFileIndex >= 0
    ? readFileSync(process.argv[successTextFileIndex + 1], "utf8")
    : successTextIndex >= 0
      ? process.argv[successTextIndex + 1]
      : "COBBLE_FAKE_OK";

if (!Number.isInteger(port) || port < 1 || port > 65535) {
  throw new Error("--port must be an integer between 1 and 65535");
}

const server = await startMockLlmServer({
  host: "127.0.0.1",
  port,
  apiKey: "mock-key",
  sequence,
  repeatLast: true,
  successText,
  onEvent: (event) => {
    process.stdout.write(`${JSON.stringify(event)}\n`);
  },
});

process.stdout.write(
  `${JSON.stringify({
    type: "ready",
    baseURL: server.baseURL,
    port: server.port,
  })}\n`,
);

let closing = false;
async function close() {
  if (closing) return;
  closing = true;
  await server.close();
  process.exit(0);
}

process.on("SIGINT", close);
process.on("SIGTERM", close);
