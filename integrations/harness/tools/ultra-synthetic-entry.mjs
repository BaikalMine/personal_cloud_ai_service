import { writeFile } from 'node:fs/promises';

// A public-domain 1x1 PNG, created inside the disposable fixture container.
await writeFile('/fixture-image.png', Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/aS8AAAAASUVORK5CYII=', 'base64'));
await import('/fixture/ultra-images-fixture.mjs');
