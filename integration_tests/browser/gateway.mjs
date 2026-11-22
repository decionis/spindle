import {spawn} from "node:child_process";
import {createServer} from "node:net";
import {fileURLToPath} from "node:url";

const root = fileURLToPath(new URL("../../", import.meta.url));

// A free loopback port, so a gateway can be stopped and started again on the
// same address.
export function freePort() {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const {port} = server.address();
      server.close(() => resolve(port));
    });
  });
}

// Starts the test-only plain-HTTP gateway (hosted_fixture -plain). It prints
// one JSON line with the workspace URL. stop() ends it and waits.
export async function startGateway({port, data, linkTTL} = {}) {
  const args = ["-plain"];
  if (port) args.push("-addr", `127.0.0.1:${port}`);
  if (data) args.push("-data", data);
  if (linkTTL) args.push("-link-ttl", linkTTL);
  const child = spawn(`${root}/bin/hosted-browser-fixture`, args, {cwd: root, stdio: ["ignore", "pipe", "pipe"]});
  const closed = new Promise((resolve) => child.once("close", resolve));
  let output = "";
  const config = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(`Fixture did not start: ${output}`)), 20000);
    child.stderr.on("data", (chunk) => { output += chunk; });
    child.stdout.on("data", (chunk) => {
      output += chunk;
      if (output.includes("\n")) { clearTimeout(timer); resolve(JSON.parse(output.trim().split("\n")[0])); }
    });
    child.once("error", (error) => { clearTimeout(timer); reject(error); });
    child.once("exit", (code) => { clearTimeout(timer); reject(new Error(`Fixture exited (${code}): ${output}`)); });
  });
  return {
    url: config.url,
    async stop() {
      child.kill("SIGTERM");
      const force = setTimeout(() => child.kill("SIGKILL"), 5000);
      await closed;
      clearTimeout(force);
    },
  };
}
