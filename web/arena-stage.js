(() => {
  'use strict';
  const phase = window.ArenaClient.phase;
  const cycle = 3900;
  const label = (el,text) => { if(el.textContent!==String(text)) el.textContent = String(text); };
  const roundNo = n => String(Math.max(1,n)).padStart(2,'0');

  // The same elimination clock is used by the preview and the 192x1080
  // source. One screen joining mid-round must not restart the reveal.
  function alive(n,progress) {
    if (n <= 2) return n;
    return Math.max(2, n-Math.floor(Math.min(1,Math.pow(progress/.78,.77))*(n-2)));
  }
  function mount(root) {
    root.classList.add('oct-stage');
    root.innerHTML = `
      <div class="oct-head"><i></i>八角笼<i></i></div>
      <div class="oct-entry">
        <span class="oct-entry-title">报名条件</span>
        <strong>粉丝团灯牌</strong>
        <div class="oct-level">
          <svg viewBox="0 0 28 28" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true">
            <path d="M8 16 5 26l6-2 3 2 3-2 6 2-3-10"/>
            <path d="m10 2-6 6v7l6 6h8l6-6V8l-6-6z" fill="var(--panel)"/>
            <path fill="currentColor" stroke="none" d="M14 17 9 12C6 8 11 5 14 9c3-4 8-1 5 3z"/>
          </svg>
          <span class="oct-level-text">1 级及以上</span>
        </div>
        <span class="oct-limit">每日限中 1 次</span>
      </div>
      <div class="oct-ring">
        <svg viewBox="0 0 180 180" aria-hidden="true">
          <defs>
            <pattern id="oct-mesh" patternUnits="userSpaceOnUse" width="18" height="18">
              <path d="M0 0L18 18M18 0L0 18" stroke="#c1d4e1" stroke-opacity=".065" stroke-width="1.4"/>
            </pattern>
          </defs>
          <path class="oct-cage-base" d="M55 6H125L174 55V125L125 174H55L6 125V55Z"/>
          <path d="M55 6H125L174 55V125L125 174H55L6 125V55Z" fill="url(#oct-mesh)"/>
          <path class="oct-cage-ticks" pathLength="552" d="M55 6H125L174 55V125L125 174H55L6 125V55Z"/>
          <path class="oct-cage-progress" pathLength="100" d="M90 6H125L174 55V125L125 174H55L6 125V55L55 6Z"/>
          <path d="M59 16H121L164 59V121L121 164H59L16 121V59Z" stroke="#53616b" stroke-width="1.5" fill="none"/>
        </svg>
        <div class="oct-ring-inner">
          <strong class="oct-counter">0</strong>
          <svg class="oct-check" viewBox="0 0 68 56" fill="none" hidden aria-hidden="true"><path stroke="currentColor" stroke-width="9" d="M6 27L25 45L62 9"/></svg>
          <span class="oct-ring-label">已报名</span>
        </div>
      </div>
      <div class="oct-call"><div class="oct-kicker"></div><div class="oct-word"></div></div>
      <div class="oct-contest">
        <div class="oct-standings"><span class="oct-cap">本轮胜率</span><span class="oct-page"></span></div>
        <div class="oct-empty">
          <svg viewBox="0 0 48 48" fill="none" stroke="currentColor" stroke-width="2.7" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true"><path d="M6 35V11L13 5H35L42 11V31L35 38H22L13 44V38Z"/><path d="M15 17H33M15 26H26"/></svg>
          <span class="oct-status"></span><small class="oct-hint"></small>
        </div>
        <div class="oct-list"></div>
        <div class="oct-exit" hidden><small>本轮出局</small><strong></strong></div>
      </div>
      <div class="oct-entrance" hidden>
        <div class="oct-sigil" aria-hidden="true">
          <svg viewBox="0 0 80 80" fill="none" stroke="currentColor" stroke-linejoin="round" stroke-width="5">
            <path class="oct-warn" d="M40 9 74 69H6ZM40 29V49M40 55V61"/>
            <path class="oct-crown" d="M8 24 28 36 40 12 52 36 72 24 64 57H16ZM18 66H62"/>
          </svg>
        </div>
        <strong class="oct-intro-name"></strong>
        <span class="oct-intro-line"></span>
        <b class="oct-intro-rate">主播胜率 50%</b>
      </div>
      <div class="oct-trophy" hidden>
        <svg class="oct-award" viewBox="0 0 88 80" fill="none" stroke="currentColor" stroke-width="5" aria-hidden="true">
          <path d="M22 10H66V28C66 46 53 55 44 55C35 55 22 46 22 28ZM44 55V70M29 72H59M21 17H7V23Q7 41 26 42M67 17H81V23Q81 41 62 42"/>
          <path d="M44 19L47 26L55 27L49 32L51 40L44 36L37 40L39 32L33 27L41 26Z" fill="currentColor" stroke="none"/>
        </svg>
        <strong class="oct-victor"></strong>
        <span class="oct-victor-id" hidden></span>
        <div class="oct-win-odds"><span class="oct-rate-label">开打时胜率</span><strong class="oct-win-rate"></strong></div>
        <span class="oct-round-note"></span>
      </div>
      <div class="oct-foot"><div class="oct-fan">每轮名额</div><div class="oct-number">1 人</div></div>`;
    const el = key => root.querySelector('.oct-'+key);
    const nodes = {};
    for (const k of ['counter','check','ring-label','cage-progress','kicker','word','cap','page','empty','status','hint','list','exit','trophy','victor','round-note','level-text','win-rate','rate-label','entrance','intro-name','intro-line','intro-rate']) nodes[k]=el(k);
    let s=null,healthy=true,lastFrame='',lastRoster='',lastRound='',pageStart=0,distinguish=[];
    function suffixes(players){
      const byName=new Map(),byTail=new Map();
      for(const {uid,name} of players){
        const key=name+'#'+uid.slice(-4);
        byName.set(name,(byName.get(name)||0)+1);
        byTail.set(key,(byTail.get(key)||0)+1);
      }
      return players.map(({name,uid,host},idx)=>{
        if(host)return '';
        if(byName.get(name)===1)return '';
        const tail=uid.slice(-4);
        return uid.length>4 && byTail.get(name+'#'+tail)===1?'尾号 '+tail:'报名号 '+(idx+(players[0]?.host?0:1));
      });
    }
    function list(indices, selected=-1) {
      const key = indices.join(',') + '/' + selected + '/' + s.round + '/' + s.totalWeight;
      if (key===lastRoster) return;
      lastRoster=key;
      const frag=document.createDocumentFragment();
      for (const i of indices) {
        const row=document.createElement('div');
        row.className='oct-person'+(i===selected?' chosen':'');
        const pl=s.players[i],name=document.createElement('span');
        name.textContent=pl.host?'♛ '+pl.name:pl.name;
        if(pl.host)row.classList.add('oct-host');
        const units=Array.from(pl.name).reduce((n,c)=>n+(/^[\x20-\x7e]$/.test(c)?.58:1),0);
        name.style.fontSize=Math.max(18,Math.min(23,Math.floor(169/units)))+'px';
        const chance=document.createElement('b');
        chance.className='oct-chance';
        chance.textContent=ArenaClient.odds(pl,s.totalWeight);
        const extra=document.createElement('small');
        if(distinguish[i]){
          extra.className='oct-twin';
          extra.textContent=distinguish[i];
        }else{
          extra.className='oct-track';
          extra.setAttribute('aria-hidden','true');
          const bar=document.createElement('i');
          bar.style.width=(pl.host?50:100*pl.weight/s.totalWeight)+'%';
          extra.appendChild(bar);
        }
        row.append(name,extra,chance);
        frag.appendChild(row);
      }
      nodes.list.replaceChildren(frag);
    }
    function tick() {
      if (!s || root.hidden) return;
      const now=Date.now(),p=phase(s,now),total=s.players.length;
      const host=ArenaClient.hasHost(s),viewers=ArenaClient.viewerCount(s);
      const perPage=host?5:6;
      const pages=Math.max(1,Math.ceil(viewers/perPage));
      const page=Math.floor(Math.max(0,now-pageStart)/cycle)%pages;
      const rolling=p==='drawing',done=p==='result',started=p==='open',choosing=p==='choosing';
      const elapsed=now-s.startedAt;
      const intro=choosing?'choose':started&&host&&elapsed<3000?(elapsed<1150?'warm':'enter'):'';
      const n=s.order.length;
      const spot=s.effect==='spotlight';
      const pct=rolling?Math.max(0,Math.min(1,(now-s.drawnAt)/(s.revealAt-s.drawnAt))):0;
      const playing=rolling?(spot?n:alive(n,pct)):viewers;
      const step=rolling ? (spot?Math.floor(34*(1-(1-pct)**2)):Math.floor(pct*58)) : 0;
      const key=[s.version,p,intro,rolling?step:page,playing,healthy,s.connected].join(':');
      if(key===lastFrame) return;
      lastFrame=key;
      root.dataset.phase=p;
      root.dataset.effect=s.effect;
      if(root.dataset.intro!==intro)root.dataset.intro=intro;
      nodes.entrance.hidden=!intro;
      nodes.counter.hidden=done||choosing;
      nodes.check.style.display=done||choosing?'block':'none';
      nodes.check.removeAttribute('hidden');
      nodes.trophy.hidden=!done;
      nodes.empty.hidden=!!total;
      nodes.list.hidden=!total;
      nodes.exit.hidden=true;
      nodes['cage-progress'].style.strokeDashoffset=String(done||choosing?0:100*(1-pct));
      label(nodes.counter,playing);
      nodes.counter.style.fontSize= Math.min(66,Math.floor(185/Math.max(1,String(playing).length)))+'px';
      label(nodes['ring-label'],choosing?'主播获胜':done?(ArenaClient.hostWon(s)?'主播点选':host?'击败主播':'本轮选中'):rolling&&!spot?'还剩':'已报名');
      const available=healthy && s.connected==='connected';
      // Eligibility belongs to the room, so it stays visible through every round phase.
      label(nodes['level-text'],(s.minMedalLevel||1)+' 级及以上');
      if(intro){
        label(nodes['intro-name'],intro==='warm'?'主播正在':'耐肘王');
        label(nodes['intro-line'],choosing?'赢下了乱斗！':intro==='warm'?'热身……':'加入了战斗！');
        label(nodes['intro-rate'],choosing?'等待主播点选':'主播胜率 50%');
        return;
      }
      if(done) {
        const idx=ArenaClient.recipientIndex(s),win=s.players[idx];
        label(nodes['rate-label'],host?'开打时乱斗胜率':'开打时胜率');
        label(nodes.victor,win.name);
        label(nodes['win-rate'],ArenaClient.odds(win,s.totalWeight));
        const detail=el('victor-id');
        detail.hidden=!distinguish[idx];
        label(detail,distinguish[idx]);
        const units=Array.from(win.name).reduce((sum,c)=>sum+(/^[\x20-\x7e]$/.test(c) ? 0.57 : 1),0);
        const rows=Math.max(1,Math.ceil(units/6.15));
        let size=38;
        nodes.victor.style.fontSize=size+'px';
        while(size>17 && (nodes.victor.scrollHeight>270 || (size>23 && nodes.victor.scrollHeight>Math.ceil(size*1.34*rows)+2))){size-=1;nodes.victor.style.fontSize=size+'px';}
        label(nodes['round-note'],s.previous.length?'重抽 · 第'+roundNo(s.round)+'轮':'第 '+roundNo(s.round)+' 轮');
        return;
      }
      if(rolling){
        label(nodes.kicker,'第 '+roundNo(s.round)+' 轮');
        label(nodes.word,spot?'正在点名':playing===2?'最后两人':'正在开打');
        nodes.word.style.fontSize='30px';
        label(nodes.cap,'开打时胜率');
        label(nodes.page,'');
        if(spot) {
          const seq=Math.min(33,step);
          const i=Math.max(0,(n-1+seq-33)%n+n)%n;
          const base=Math.max(0,Math.min(n-6,i-2));
          list(s.order.slice(base,base+6),s.order[i]);
        } else {
          const left=n-playing;
          const size=left>0?5:6;
          // Display the next players at risk. No order is exposed in the
          // two-person finish, and the last name does not move until reveal.
          const group=s.order.slice(left,left+size).sort((a,b)=>a-b);
          list(group);
          if(left>0){
            nodes.exit.hidden=false;
            const last=s.order[left-1];
            label(nodes.exit.querySelector('strong'),s.players[last].name);
            label(nodes.exit.querySelector('small'),distinguish[last]?'出局 · '+distinguish[last]:'本轮出局');
          }
        }
        return;
      }
      const len=Array.from(s.keyword).length;
      label(nodes.kicker,!available?'弹幕未连接':started?'弹幕发送':'开场后发');
      label(nodes.word,s.keyword);
      nodes.word.style.fontSize=(len<=3?37:len<=4?32:len<=6?26:21)+'px';
      label(nodes.cap,host?'乱斗胜率':'本轮胜率');
      label(nodes.page,pages>1?(page+1)+'/'+pages:'');
      if(!total) {
        label(nodes.status,started?'虚位以待':'等待开场');
        label(nodes.hint,started?'每人可报名一次':'主播手动开打');
        list([]);
      } else {
        const start=page*perPage+Number(host);
        const indices=Array.from({length:Math.min(perPage,total-start)},(_,i)=>i+start);
        if(host)indices.unshift(0);
        list(indices);
      }
    }
    const timer=setInterval(tick,75);
    return {
      update(next){
        const roundKey=next.runtime+'/'+next.round;
        if(roundKey!==lastRound){lastRound=roundKey;lastRoster='';pageStart=Date.now();}
        if(!s||s.runtime!==next.runtime||s.round!==next.round||s.players.length!==next.players.length){
          distinguish=suffixes(next.players);
          lastRoster='';
        }
        if(next.group){
          label(el('fan'),'粉丝群');
          label(el('number'),next.group);
        }
        s=next;
        lastFrame='';
        tick();
      },
      health(ok){healthy=ok;tick();},
      dispose(){clearInterval(timer);}
    };
  }
  window.ArenaStage={mount,alive};
})();
