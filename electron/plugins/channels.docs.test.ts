// The OneBot plugin in the docs works as it is printed: it is taken from the
// page and talks to a small OneBot 11 server.
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

import { afterEach, describe, expect, it, vi } from 'vitest';
import { WebSocketServer, type WebSocket as Peer } from 'ws';

const page = join(__dirname, '../../website/docs-src/plugins/api-reference.md');
const undo: Array<() => unknown> = [];
afterEach(async () => {
    for (const f of undo.splice(0).reverse()) await f();
});

describe('the OneBot plugin in the docs', () => {
    it('hands messages over and sends answers', async () => {
        const part = (await readFile(page, 'utf8')).split('### Usage: QQ through OneBot')[1];
        const manifest = JSON.parse(/```json\n([\s\S]*?)```/.exec(part)![1]);
        expect(manifest.permissions).toEqual(['channels:register']);
        const dir = await mkdtemp(join(tmpdir(), 'alma-onebot-'));
        undo.push(() => rm(dir, { recursive: true, force: true }));
        await writeFile(join(dir, 'main.mjs'), /```javascript\n([\s\S]*?)```/.exec(part)![1]);

        const server = new WebSocketServer({ port: 0, host: '127.0.0.1' });
        undo.push(() => new Promise(done => server.close(done)));
        const got: any[] = [];
        let fail = false;
        const urls: string[] = [];
        const connected = new Promise<{ peer: Peer; url: string }>(done =>
            server.on('connection', (peer, req) => {
                urls.push(req.url ?? '');
                peer.on('message', raw => {
                    const m = JSON.parse(String(raw));
                    got.push(m);
                    peer.send(JSON.stringify({ status: fail ? 'failed' : 'ok', retcode: fail ? 1400 : 0, wording: fail ? 'not in the group' : '', echo: m.echo }));
                });
                done({ peer, url: req.url ?? '' });
            })
        );
        await new Promise(done => server.on('listening', done));

        const receive = vi.fn(async () => 'queued');
        let definition: any;
        let token = 's';
        let changed = () => {};
        const { activate } = await import(/* @vite-ignore */ pathToFileURL(join(dir, 'main.mjs')).href);
        const plugin = await activate({
            channels: { register: (d: any) => ((definition = d), { receive, dispose() {} }) },
            settings: {
                get: (key: string) => ({ url: `ws://127.0.0.1:${(server.address() as any).port}`, token })[key],
                onDidChange: (listener: () => void) => ((changed = listener), { dispose() {} }),
            },
            logger: { warn: vi.fn() },
        });
        undo.push(() => plugin.dispose());
        const { peer, url } = await connected;
        expect(url).toBe('/?access_token=s');

        const from = { post_type: 'message', self_id: 10001, user_id: 7, sender: { nickname: 'ann', card: 'Ann' } };
        peer.send(JSON.stringify({ post_type: 'meta_event', meta_event_type: 'heartbeat', self_id: 10001 }));
        peer.send(
            JSON.stringify({
                ...from,
                message_type: 'group',
                message_id: 5,
                group_id: 42,
                message: [
                    { type: 'at', data: { qq: '10001' } },
                    { type: 'text', data: { text: ' hello' } },
                ],
            })
        );
        peer.send(JSON.stringify({ ...from, message_type: 'private', message_id: 6, message: [{ type: 'text', data: { text: 'hi' } }] }));
        await vi.waitFor(() => expect(receive).toHaveBeenCalledTimes(2), { timeout: 10_000 });
        expect(receive.mock.calls).toEqual([
            [{ id: 5, account: 10001, chatId: 42, chatName: undefined, kind: 'group', sender: { id: 7, name: 'Ann' }, text: 'hello', mentioned: true }],
            [{ id: 6, account: 10001, chatId: 7, chatName: undefined, kind: 'private', sender: { id: 7, name: 'Ann' }, text: 'hi', mentioned: false }],
        ]);

        await definition.send({ account: '10001', chatId: '42', kind: 'group', text: 'Hello Ann', replyTo: '5' });
        await definition.send({ account: '10001', chatId: '7', kind: 'private', text: 'Hi', replyTo: '6' });
        expect(got.map(m => [m.action, m.params])).toEqual([
            [
                'send_msg',
                {
                    message_type: 'group',
                    group_id: '42',
                    message: [
                        { type: 'reply', data: { id: '5' } },
                        { type: 'text', data: { text: 'Hello Ann' } },
                    ],
                },
            ],
            ['send_msg', { message_type: 'private', user_id: '7', message: [{ type: 'text', data: { text: 'Hi' } }] }],
        ]);
        fail = true;
        await expect(definition.send({ chatId: '42', kind: 'group', text: 'x' })).rejects.toThrow('not in the group');

        token = 'new';
        changed();
        await vi.waitFor(() => expect(urls).toEqual(['/?access_token=s', '/?access_token=new']), 15_000);
    }, 30_000);
});
