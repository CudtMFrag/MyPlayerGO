// Runs the search matcher's tests with plain Node (no test runner in this
// project): `node src/lib/search/test/run.mjs` from frontend/. Node strips
// the TypeScript types; this hook resolves extensionless relative imports
// ("./cjk") to their .ts files the way Vite does.
import { register } from 'node:module';

register(
  'data:text/javascript,' +
    encodeURIComponent(`
export async function resolve(spec, ctx, next) {
  if ((spec.startsWith('./') || spec.startsWith('../')) && !/\\.[a-z]+$/i.test(spec)) {
    try { return await next(spec + '.ts', ctx); } catch {}
  }
  return next(spec, ctx);
}`),
);

const { run } = await import('./match.test.ts');
const failed = run();
process.exitCode = failed ? 1 : 0;
