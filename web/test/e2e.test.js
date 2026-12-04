// 端到端测试：需要先启动服务器。
//   RELAY_URL=ws://127.0.0.1:18080/ws node web/test/e2e.test.js
'use strict';

require('./ws-polyfill.js'); // Node 18 没有全局 WebSocket

const assert = require('assert');
const R = require('../relay.js');

const url = process.env.RELAY_URL || 'ws://127.0.0.1:18080/ws';

function once(c, ev, timeoutMs = 5000) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('timeout waiting ' + ev)), timeoutMs);
    c.on(ev, (data) => {
      clearTimeout(timer);
      resolve(data);
    });
  });
}

function payloadText(bytes) {
  const raw = R.fromUtf8(bytes);
  try {
    const obj = JSON.parse(raw);
    if (obj && typeof obj.text === 'string') return obj.text;
  } catch (e) {}
  return raw;
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

// 模拟浏览器 sessionStorage：Node 里没有，注入同一份即可测“整页刷新”。
function memStore() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); }
  };
}

async function waitFor(fn, timeoutMs = 5000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const v = fn();
    if (v) return v;
    await sleep(20);
  }
  throw new Error('condition not met in ' + timeoutMs + 'ms');
}

(async () => {
  const a = new R.RelayClient({ url, token: 'alice' });
  const relaysA = [];
  a.on('relay', (m) => relaysA.push(payloadText(m.payload)));

  await a.connect();
  console.log('ok 连接 A');

  const createdP = once(a, 'created');
  a.create('', { name: 'alice' }, 'relay');
  const created = await createdP;
  assert.match(created.code, /^[A-Z2-9]{4}$/);
  assert.strictEqual(created.slot, 1);
  console.log('ok 建房', created.code);

  const b = new R.RelayClient({ url, token: 'bob' });
  const relaysB = [];
  b.on('relay', (m) => relaysB.push(payloadText(m.payload)));
  await b.connect();
  console.log('ok 连接 B');

  const peerJoinP = once(a, 'peerJoin');
  const joinedP = once(b, 'joined');
  b.join(created.code, '', { name: 'bob' });
  const joined = await joinedP;
  assert.strictEqual(joined.slot, 2);
  assert.strictEqual(joined.members.length, 2);
  const pj = await peerJoinP;
  assert.strictEqual(pj.slot, 2);
  console.log('ok 加入房间，成员快照正确');

  const relayP = once(a, 'relay');
  b.relay({ t: 'chat', text: 'hello' });
  const got = await relayP;
  assert.strictEqual(got.from, 2);
  assert.strictEqual(got.seq, 1);
  console.log('ok 广播转发 seq=1');

  const privP = once(b, 'relay');
  a.relay({ t: 'chat', text: 'secret' }, [2]);
  const priv = await privP;
  assert.strictEqual(priv.from, 1);
  assert.strictEqual(priv.seq, 2);
  console.log('ok 定向转发 seq=2');

  // 模拟断线：客户端主动断开，随后自动带 sid+lastSeq 重连
  const resumedP = once(a, 'resumed', 10000);
  a.ws.close();
  await sleep(300);
  b.relay({ t: 'chat', text: 'while-offline' });
  const resumed = await resumedP;
  assert.strictEqual(resumed.code, created.code);
  assert.strictEqual(resumed.slot, 1);
  console.log('ok 自动重连，missed =', resumed.missed);

  await waitFor(() => relaysA.includes('while-offline'));
  console.log('ok 断线期间的消息被补发');

  // ---- 整页刷新：新客户端从同一份 sessionStorage 恢复同一房间/slot
  const store = memStore();
  const c = new R.RelayClient({ url, token: 'carol', resumeKey: 'reload', storage: store });
  await c.connect();
  const cCreatedP = once(c, 'created');
  // 这一间故意不传 gameType，覆盖旧客户端不带尾部字段的 CREATE 路径。
  c.create('', { name: 'carol' });
  const cRoom = await cCreatedP;
  assert.strictEqual(cRoom.slot, 1);

  const d = new R.RelayClient({ url, token: 'dave' });
  await d.connect();
  const dJoinedP = once(d, 'joined');
  d.join(cRoom.code, '', { name: 'dave' });
  await dJoinedP;
  let dLeft = false;
  d.on('peerLeave', () => { dLeft = true; });
  await sleep(100);

  const offlineP = once(d, 'peerOffline', 5000);
  c.flushSave();
  c.close(); // 模拟页面卸载：连接关闭，存档保留
  await offlineP;

  const rejoinedP = once(d, 'peerRejoin', 5000);
  const c2 = new R.RelayClient({ url, token: 'carol', resumeKey: 'reload', storage: store });
  assert.strictEqual(c2.restored, true, '新页面应恢复存档');
  assert.strictEqual(c2.code, cRoom.code);
  const c2ResumedP = once(c2, 'resumed', 8000);
  await c2.connect();
  const c2Resumed = await c2ResumedP;
  await rejoinedP;
  assert.strictEqual(c2Resumed.slot, cRoom.slot, '刷新后 slot 不变');
  assert.strictEqual(c2Resumed.code, cRoom.code);
  assert.strictEqual(dLeft, false, '刷新不应广播 PEER_LEAVE');
  console.log('ok 整页刷新恢复同一 slot');

  // 主动离开：存档必须被清掉，刷新后不再自动回房
  c2.leave();
  assert.strictEqual(R.hasSavedSession('reload', store), false);
  console.log('ok 主动离开清除刷新存档');

  // 失效 sid：服务端回 ROOM_NOT_FOUND + 4004，客户端清存档
  const badStore = memStore();
  badStore.setItem('relay.resume.bad', JSON.stringify({
    v: 1, sid: '00'.repeat(16), lastSeq: 0, code: 'ZZZZ', slot: 1
  }));
  const bad = new R.RelayClient({ url, token: 'eve', resumeKey: 'bad', storage: badStore });
  const badErrP = once(bad, 'serverError', 5000);
  const badStoppedP = once(bad, 'stopped', 5000);
  const badConnect = bad.connect();
  const badErr = await badErrP;
  assert.strictEqual(badErr.name, 'ROOM_NOT_FOUND');
  const badStopped = await badStoppedP;
  assert.strictEqual(badStopped.code, 4004);
  assert.strictEqual(R.hasSavedSession('bad', badStore), false);
  await badConnect.catch(() => {});
  console.log('ok 会话失效回 4004 并清存档');

  c2.close();
  d.close();

  const kickedP = once(b, 'kicked');
  a.kick(2);
  await kickedP;
  console.log('ok 房主踢人');

  a.close();
  b.close();
  console.log('e2e all passed');
  process.exit(0);
})().catch((err) => {
  console.error('e2e failed:', err.message);
  process.exit(1);
});
