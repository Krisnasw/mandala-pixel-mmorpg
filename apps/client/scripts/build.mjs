// Build the served client bundle from the readable source.
// app.js is kept readable in src/ and minified in site/; esbuild minifies it. heroworker.js and
// clock.js are already in shipped form in src/, so they are copied across to keep site/ in step.
// Run after editing anything in src/; never hand-edit the minified site/app/app.js.
import { build } from "esbuild";
import { copyFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const client = join(dirname(fileURLToPath(import.meta.url)), "..");
const src = (p) => join(client, "src", p);
const site = (p) => join(client, "site", p);

await build({
  entryPoints: [src("app.js")],
  outfile: site("app/app.js"),
  minify: true,
  legalComments: "none",
  logLevel: "info",
});
copyFileSync(src("heroworker.js"), site("heroworker.js"));
copyFileSync(src("clock.js"), site("clock.js"));
console.log("client build: app.js minified -> site/app/app.js, heroworker.js + clock.js copied");
