import path from "node:path";
import process from "node:process";
import { randomUUID } from "node:crypto";

import { DeepSeekHarness } from "@deepseek-ai/dsh-sdk-client";

const repoRoot = path.resolve(import.meta.dirname, "..", "..");
const sessionId = `session-${randomUUID().replaceAll("-", "")}`;
const harness = new DeepSeekHarness({
  profile: "cobble-sdk",
  patches: [path.join(repoRoot, "harness", "patches", "cobble-sdk-fake-provider.yml")],
  dshHome: path.join(repoRoot, ".runtime", "dsh-home"),
  cwd: repoRoot,
  processCwd: repoRoot,
  provider: "cobble-mock",
  model: "cobble-mock",
  maxTokens: 4096,
});

try {
  const result = await harness.run("Reply with exactly COBBLE_SDK_OK and nothing else.", {
    sessionId,
  });
  process.stdout.write(
    `${JSON.stringify({
      type: "result",
      sessionId: result.sessionId,
      finalResponse: result.finalResponse,
      eventCount: result.events.length,
      notificationCount: result.notifications.length,
    })}\n`,
  );
  if (!result.finalResponse.includes("COBBLE_SDK_OK")) {
    process.exitCode = 1;
  }
} finally {
  await harness.close();
}
