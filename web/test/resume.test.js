// resume.test.js — RelayClient 的 sessionStorage 刷新恢复（不需要服务器）。
// 运行：node web/test/resume.test.js
'use strict';

const assert = require('assert');
const R = require('../relay.js');

const KEY = 'relay.resume.test';

function memStore(initial) {
  const map = new Map(Object.entries(initial || {}));
  return {
    getItem(k) {
      return map.has(k) ? map.get(k) : null;
    },
    setItem(k, v) {
      map.set(k, String(v));
    },
    removeItem(k) {
      map.delete(k);
    }
  };
}

let passed = 0;
function eq(actual, expected, label) {
  assert.strictEqual(actual, expected, label + ': got ' + actual + ', want ' + expected);
  passed++;
}
function ok(value, label) {
  assert.ok(value, label);
  passed++;
}

// ---- 未进房 / 未开启持久化：不写存档
{
  const store = memStore();
  const c = new R.RelayClient({ url: 'ws://x/ws', storage: store });
  c.saveState();
  eq(R.hasSavedSession('test', store), false, '未传 resumeKey 不写存档');

  const c2 = new R.RelayClient({ url: 'ws://x/ws', resumeKey: 'test', storage: store });
  c2.saveState();
  eq(c2.restored, false, '没有存档时 restored=false');
  eq(R.hasSavedSession('test', store), false, '未 joined 不写存档');
}

// ---- 保存：sid 转 hex、lastSeq / code / slot / extra 一起落盘
{
  const store = memStore();
  const c = new R.RelayClient({ url: 'ws://x/ws', resumeKey: 'test', storage: store });
  c.joined = true;
  c.sid = new Uint8Array(16);
  c.sid[0] = 0xab;
  c.sid[15] = 0xcd;
  c.code = 'K7QF';
  c.slot = 2;
  c.lastSeq = 42;
  c.setExtra({ mySecret: '1234', round: 1 });
  c.flushSave();

  ok(R.hasSavedSession('test', store), 'joined 后写入存档');
  const raw = JSON.parse(store.getItem(KEY));
  eq(raw.v, 1, '存档版本');
  eq(raw.sid.length, 32, 'sid 为 32 位 hex');
  eq(raw.sid.slice(0, 2), 'ab', 'sid 首字节');
  eq(raw.sid.slice(30), 'cd', 'sid 末字节');
  eq(raw.code, 'K7QF', '房间码');
  eq(raw.slot, 2, '槽位');
  eq(raw.lastSeq, 42, 'lastSeq');
  eq(raw.extra.mySecret, '1234', 'extra 随存档保存');

  // ---- 新页面（同一份 storage）恢复：joined/sid/lastSeq/extra 都在
  const restored = new R.RelayClient({ url: 'ws://x/ws', resumeKey: 'test', storage: store });
  eq(restored.restored, true, '恢复标记');
  eq(restored.joined, true, '恢复后 joined');
  eq(restored.code, 'K7QF', '恢复 code');
  eq(restored.slot, 2, '恢复 slot');
  eq(restored.lastSeq, 42, '恢复 lastSeq');
  eq(restored.extra.mySecret, '1234', '恢复 extra');
  eq(restored.sid.length, 16, '恢复 sid 长度');
  eq(restored.sid[0], 0xab, '恢复 sid 内容');
  eq(restored.sid[15], 0xcd, '恢复 sid 末尾');

  // 恢复后的下一次 HELLO 必须带 RESUME：body 第 2 字节（帧偏移 9）为 flags bit0。
  const hello = R.encodeHello('tok', restored.sid, restored.lastSeq);
  eq(hello[4], 1, 'HELLO 协议版本');
  eq(hello[5], 0x01, 'HELLO op');
  eq(hello[9], 1, 'HELLO resume flag');

  // ---- 主动离开：清存档；但同一连接上的 sid 保留，可再次进房
  restored.leave();
  eq(R.hasSavedSession('test', store), false, 'leave 清存档');
  eq(restored.joined, false, 'leave 后 joined=false');
  eq(restored.sid.length, 16, 'leave 后保留 sid（同一连接可再进房）');
  eq(restored.code, null, 'leave 后 code 清空');

  restored.joined = true;
  restored.code = 'NEW1';
  restored.slot = 1;
  restored.flushSave();
  ok(R.hasSavedSession('test', store), 'leave 后同一连接再进房可重新落盘');
  eq(JSON.parse(store.getItem(KEY)).code, 'NEW1', '新房间码写入存档');
}

// ---- 刷新关闭（1000）保留存档；4004 会话失效清存档
{
  const store = memStore();
  const c = new R.RelayClient({ url: 'ws://x/ws', resumeKey: 'test', storage: store });
  c.joined = true;
  c.sid = new Uint8Array(16);
  c.code = 'K7QF';
  c.lastSeq = 7;
  c.close(); // 页面 beforeunload 走这条：flushSave + close
  ok(R.hasSavedSession('test', store), 'close 时落盘');
  c.onClose({ code: 1000, reason: 'bye' });
  ok(R.hasSavedSession('test', store), '正常关闭不清存档');

  c.onClose({ code: 4004, reason: 'session expired' });
  eq(R.hasSavedSession('test', store), false, '4004 清存档');
  eq(c.joined, false, '4004 后 joined=false');
  eq(c.sid, null, '4004 后 sid 清空');
}

// ---- 坏数据：截断 JSON、非 32 位 hex 的 sid、版本不符都不恢复
{
  const bad = memStore({ [KEY]: '{' });
  eq(R.hasSavedSession('test', bad), false, '坏 JSON 不恢复');

  const shortSid = memStore({ [KEY]: JSON.stringify({ v: 1, sid: 'ab', lastSeq: 1 }) });
  eq(R.hasSavedSession('test', shortSid), false, '短 sid 不恢复');

  const notHex = memStore({ [KEY]: JSON.stringify({ v: 1, sid: 'z'.repeat(32), lastSeq: 1 }) });
  eq(R.hasSavedSession('test', notHex), false, '非 hex sid 不恢复');

  const oldVersion = memStore({ [KEY]: JSON.stringify({ v: 0, sid: '00'.repeat(16) }) });
  eq(R.hasSavedSession('test', oldVersion), false, '旧版本不恢复');

  const restored = new R.RelayClient({ url: 'ws://x/ws', resumeKey: 'test', storage: bad });
  eq(restored.restored, false, '坏数据构造不抛错');

  // storage 本身不可用（隐私模式/禁用）：静默降级
  const broken = {
    getItem() { throw new Error('denied'); },
    setItem() { throw new Error('denied'); },
    removeItem() { throw new Error('denied'); }
  };
  const fallback = new R.RelayClient({ url: 'ws://x/ws', resumeKey: 'test', storage: broken });
  eq(fallback.restored, false, 'storage 异常不恢复');
  fallback.joined = true;
  fallback.sid = new Uint8Array(16);
  fallback.flushSave(); // 不抛错
  passed++;
}

console.log('resume ok: ' + passed + ' assertions');
