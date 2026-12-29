(() => {
  'use strict';
  // The operator and the capture source read the same local result. They
  // never generate a live winner in JavaScript.
  function watch(onView, onHealth = () => {}) {
    let current = null, loading = false, dirty = false, pending = 0;
    let ok = null;
    function health(healthy) {
      if (ok !== healthy) { ok = healthy; onHealth(healthy); }
    }
    function adopt(next) {
      if (current && next.runtime !== current.runtime) { location.reload(); return; }
      if (current && next.version < current.version) return;
      current = next;
      health(true);
      onView(next);
    }
    async function refresh() {
      if (loading) { dirty = true; return; }
      loading = true;
      const ctl = new AbortController();
      const timeout = setTimeout(() => ctl.abort(), 4500);
      try {
        const known = current ? [current.runtime,current.version].join('.') : '';
        const r = await fetch('/api/arena?known=' + encodeURIComponent(known), {cache:'no-store',signal:ctl.signal});
        if (!r.ok) throw new Error('获取状态失败');
        if (r.status !== 204) adopt(await r.json());
        else health(true);
      } catch (e) {
        health(false);
      } finally {
        clearTimeout(timeout);
        loading = false;
        if (dirty) {dirty = false; schedule(60);}
      }
    }
    function schedule(ms) {
      if (pending) return;
      pending = setTimeout(() => {pending = 0; refresh();},ms);
    }
    async function command(action, options = {}) {
      if (!current || !ok) throw new Error('请等待本机程序恢复连接');
      const r = await fetch('/api/arena', {
        method:'POST',headers:{'Content-Type':'application/json'},
        body:JSON.stringify({action,token:current.token,...options})
      });
      const data = await r.json();
      if (!r.ok) {schedule(0);throw new Error(data.error || '操作失败，请重试');}
      adopt(data);
      return data;
    }
    schedule(0);
    setInterval(()=>schedule(0),2400);
    window.addEventListener('pageshow',()=>schedule(0));
    const stream = new EventSource('/events');
    stream.onmessage = () => schedule(45);
    stream.onerror = () => schedule(0);
    return {command,refresh};
  }
  function phase(s, now = Date.now()) {
    if (s.open) return 'open';
    if (!s.order.length) return 'idle';
    if (now < s.revealAt) return 'drawing';
    return hostWon(s) && !s.recipient ? 'choosing' : 'result';
  }
  const hasHost = s => !!s.players[0]?.host;
  const hostWon = s => !!s.players[s.order.at(-1)]?.host;
  const viewerCount = s => s.players.length - Number(hasHost(s));
  const canRedraw = s => !hostWon(s) && s.order.length > 1 + Number(hasHost(s));
  const recipientIndex = s => s.players.findIndex(p => p.uid === s.recipient);
  // Only round the displayed percentage. The draw uses integer weights.
  function odds(player, total) {
    if (player?.host) return '50%';
    if (!player?.weight || !total || player.weight > total) return '—';
    const pct = player.weight * 100 / total;
    if (pct < .01) return '<0.01%';
    if (pct < 100 && pct >= 99.995) return '>99.99%';
    return Number(pct.toFixed(2)) + '%';
  }
  window.ArenaClient = {watch, phase, odds, hasHost, hostWon, viewerCount, canRedraw, recipientIndex};
})();
