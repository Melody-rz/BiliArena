(() => {
  'use strict';
  const root = document.getElementById('arena-live');
  const stage = ArenaStage.mount(root);
  function fit() {
    const zoom = Math.min(innerWidth / 192, innerHeight / 1080);
    root.style.transform = 'scale(' + zoom + ')';
    root.style.left = Math.max(0, (innerWidth - 192 * zoom) / 2) + 'px';
    root.style.top = Math.max(0, (innerHeight - 1080 * zoom) / 2) + 'px';
  }
  window.addEventListener('resize', fit);
  fit();
  ArenaClient.watch(view => {
    root.hidden = false;
    stage.update(view);
  }, ok => stage.health(ok));
})();
