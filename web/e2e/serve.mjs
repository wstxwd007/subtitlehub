import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { createServer } from 'node:http';
import { once } from 'node:events';
import { fileURLToPath } from 'node:url';
import { join, resolve } from 'node:path';

const web = fileURLToPath(new URL('..', import.meta.url));
const dist = process.env.ADAPTIVE_BASELINE === '1' ? '../.build/adaptive-ui/baseline-dist'
  : process.env.ADAPTIVE_R3_REFERENCE === '1' ? '../.build/candidate-r3/reference-dist'
  : process.env.ADAPTIVE_R3_BUILD === '1' ? '../.build/candidate-r3/dist'
  : process.env.ADAPTIVE_R1_REFERENCE === '1' ? '../.build/adaptive-ui/adaptive-dist'
  : process.env.ADAPTIVE_R2_BUILD === '1' ? '../.build/candidate-r2/dist'
  : process.env.ADAPTIVE_R1_BUILD === '1' ? '../.build/candidate-r1/dist'
  : '../internal/webui/dist';
const root = resolve(web, dist);

export default async function startFixtureServer() {
  const assets = join(root, 'assets');
  if (!existsSync(join(root, 'index.html')) || !existsSync(assets)) throw new Error('Build the requested Svelte bundle first');

  const resources = new Map([['/', { path: join(root, 'index.html'), type: 'text/html' }]]);
  for (const name of readdirSync(assets)) {
    if (/^index-[\w-]+\.js$/.test(name)) resources.set('/assets/' + name, { path: join(assets, name), type: 'text/javascript' });
    if (/^index-[\w-]+\.css$/.test(name)) resources.set('/assets/' + name, { path: join(assets, name), type: 'text/css' });
  }
  const server = createServer((request, response) => {
    const resource = request.method === 'GET' && resources.get(request.url);
    if (!resource) {
      response.writeHead(404).end();
      return;
    }
    response.writeHead(200, { 'Content-Type': resource.type, 'Cache-Control': 'no-store' }).end(readFileSync(resource.path));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  process.env.ADAPTIVE_FIXTURE_PORT = String(server.address().port);
  return () => {
    server.closeAllConnections();
    return new Promise((finish, fail) => server.close(error => error ? fail(error) : finish()));
  };
}
