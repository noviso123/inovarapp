// O-17: despachante cross-platform do dev local.
// No Windows roda o fluxo PowerShell existente; em macOS/Linux roda o
// equivalente POSIX. Uso: node ./scripts/run-dev.mjs (npm run dev).
import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import path from "node:path";

const workspace = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
const isWindows = process.platform === "win32";
const command = isWindows ? "powershell" : "sh";
const args = isWindows
  ? ["-ExecutionPolicy", "Bypass", "-File", path.join(workspace, "scripts", "run-go.ps1")]
  : [path.join(workspace, "scripts", "run-go.sh")];

const child = spawn(command, args, { cwd: workspace, stdio: "inherit" });
child.on("error", (err) => {
  console.error(`Falha ao iniciar o dev local: ${err.message}`);
  process.exit(1);
});
child.on("exit", (code) => process.exit(code ?? 1));
