import { createServer, connect } from 'node:net';

const targets = [8096, 8197];
const servers = [];
let stopping = false;
for (const port of targets) {
  const server = createServer(client => {
    const upstream = connect({ host: '192.168.1.86', port });
    client.on('error', () => upstream.destroy());
    upstream.on('error', () => client.destroy());
    client.pipe(upstream); upstream.pipe(client);
  });
  server.on('error', error => {
    if (!stopping) {
      console.error(`Loopback bridge port ${port}: ${error.code || error.name}`);
      process.exitCode = 1;
    }
    for (const active of servers) active.close();
  });
  server.listen(port, '127.0.0.1');
  servers.push(server);
}
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => {
  stopping = true;
  for (const server of servers) server.close();
});
