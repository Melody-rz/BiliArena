(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const label = (id,text) => {if ($(id).textContent!==String(text)) $(id).textContent=String(text);};
  const {phase,hasHost,hostWon,viewerCount,canRedraw,recipientIndex} = ArenaClient;
  let enterHost=false;
  const stage = ArenaStage.mount($('arena-preview'));
  const scale = () => {
    $('arena-preview').style.transform='scale('+($('screen').getBoundingClientRect().width/192)+')';
  };
  new ResizeObserver(scale).observe($('screen'));
  scale();
  let actual=null, demo=null, busy=false, healthy=false, lastRoster='',lastStep='',lastRender='';
  const local = () => demo || actual;
  const inputValid = () => {
    const s=$('keyword').value.trim();
    return !!s && Array.from(s).length<=8 && !/[\s\p{Cc}\p{Cf}]/u.test(s);
  };
  function warn(text) {
    $('warning').hidden=!text;
    label('warning',text||'');
  }
  function confirmAction(title,body,ok) {
    const box=$('confirmBox');
    label('confirmTitle',title);label('confirmText',body);label('confirmOK',ok);
    box.returnValue='';
    return new Promise(resolve=>{
      box.addEventListener('close',()=>resolve(box.returnValue==='ok'),{once:true});
      box.showModal();
    });
  }
  function filterViewers() {
    const query=$('findViewer').value.trim().toLowerCase();
    let found=false;
    for(const row of $('roster').children){
      row.hidden=!row.dataset.identity.includes(query);
      if(!row.hidden) found=true;
    }
    $('noMatch').hidden=found;
  }
  $('findViewer').addEventListener('input',filterViewers);
  function showList(s,p) {
    const n=s.players.length, rolling=p==='drawing', done=p==='result';
    const key=[s.runtime,s.round,s.version,p].join('.');
    if(lastRoster===key)return;
    lastRoster=key;
    const choosing=p==='choosing',winner=done?recipientIndex(s):-1;
    $('findViewer').hidden=!choosing;
    $('noMatch').hidden=true;
    if(!choosing)$('findViewer').value='';
    const prev=new Set(s.previous);
    const frag=document.createDocumentFragment();
    const limit=$('roster').children.length;
    const appendOnly=p==='open'&&$('roster').dataset.key===s.runtime+'/'+s.round+'/'+p&&n>=limit;
    // Existing viewers' percentages change when someone else joins.
    if(appendOnly) {
      const scores=$('roster').querySelectorAll('.chance');
      for(let i=0;i<limit;i++){
        const pct=ArenaClient.odds(s.players[i],s.totalWeight);
        if(scores[i].textContent!==pct)scores[i].textContent=pct;
      }
    }
    const ids=Array.from({length:appendOnly?n-limit:n},(_,i)=>i+(appendOnly?limit:0));
    if(done){ids.splice(ids.indexOf(winner),1);ids.splice(Number(hasHost(s)),0,winner);}
    for(const i of ids){
      const pl=s.players[i],row=document.createElement('li');
      if(choosing&&(pl.host||prev.has(i)))continue;
      const avatar=document.createElement('i'),copy=document.createElement('span');
      const name=document.createElement('b'),uid=document.createElement('small'),mark=document.createElement('em');
      avatar.textContent=Array.from(pl.name)[0]||'·';
      avatar.setAttribute('aria-hidden','true');
      name.textContent=pl.name;
      uid.textContent=pl.host?'主播':(demo?'模拟 ':'')+'UID '+pl.uid;
      if(pl.host){avatar.textContent='♛';row.className='host';}
      copy.append(name,uid);
      if(prev.has(i)){row.className='out';mark.textContent='已跳过';}
      else {
        const rate=document.createElement('strong'),detail=document.createElement('small');
        rate.className='chance';
        rate.textContent=ArenaClient.odds(pl,s.totalWeight);
        if(i===winner) row.className='winner';
        detail.textContent=pl.host?'固定胜率':(i===winner?'已选中 · ':'')+'权重 '+pl.weight;
        mark.append(rate,detail);
      }
      row.append(avatar,copy,mark);
      if(choosing){
        row.dataset.identity=(pl.name+' '+pl.uid).toLowerCase();
        const btn=document.createElement('button');
        btn.className='primary choose';
        btn.textContent='选他';
        btn.setAttribute('aria-label','点选 '+pl.name+'，UID '+pl.uid);
        btn.type='button';
        btn.onclick=()=>act('choose',pl);
        row.appendChild(btn);
      }
      frag.appendChild(row);
    }
    if(appendOnly) $('roster').appendChild(frag);
    else $('roster').replaceChildren(frag);
    $('roster').dataset.key=s.runtime+'/'+s.round+'/'+p;
    if(done||choosing) $('roster').scrollTop=0;
    if(choosing)filterViewers();
    $('blank').hidden=n>0;
    label('blankText',p==='open'?'等待观众发「'+s.keyword+'」报名':'开始报名后，观众的昵称会出现在这里');
    label('count',choosing?(s.order.length-1)+' 人可选':viewerCount(s)+' 位观众'+(hasHost(s)?' + 主播':''));
    const oddsLabel=rolling||done||choosing?'开打时胜率':'实时胜率';
    label('odds',n?oddsLabel+(hasHost(s)?' · 仅限乱斗':' · 总权重 '+s.totalWeight):'每日限中 1 次');
  }
  function updateStage() {
    const s=local();
    if(!s)return;
    stage.update(s);
    stage.health(!!demo||healthy);
  }
  function drawUI(force=false) {
    const s=local();
    if (!s) return;
    const now=Date.now(),p=phase(s,now),drawing=p==='drawing',done=p==='result';
    const n=s.players.length,hasLive=!!demo||healthy,choosing=p==='choosing';
    const limited=now<s.limitUntil?s.limited:0;
    const finished=demo&&done&&viewerCount(s)===1;
    const step=[s.runtime,s.token,done].join(':');
    if(step!==lastStep){
      $('keyword').value=s.keyword;
      $('effect').value=s.effect;
      enterHost=(p==='open'||drawing||choosing)&&hasHost(s);
      lastStep=step;
    }
    const pct=drawing?Math.min(1,Math.max(0,(now-s.drawnAt)/(s.revealAt-s.drawnAt))):0;
    if(drawing) $('progress').firstElementChild.style.width=(pct*100)+'%';
    const current=drawing&&s.effect==='knockout'?ArenaStage.alive(s.order.length,pct):done?1:viewerCount(s);
    const stamp=[s.runtime,s.version,p,s.connected,current,healthy,busy,limited].join('/');
    if (!force && lastRender===stamp) return;
    lastRender=stamp;
    document.body.dataset.phase=p;
    const connected=s.connected==='connected';
    const labels={connected:'已连接',connecting:'正在连接',reconnecting:'正在重连',disconnected:'未连接',error:'连接失败'};
    const status=demo?'模拟模式':!healthy?'本机服务已断开':(labels[s.connected]||'未连接')+(s.room?' · '+s.room:'');
    $('connection').classList.toggle('ok',!!demo||healthy&&connected);
    label('connectionText',status);
    $('trialNotice').hidden=!demo;
    if(demo)$('trialNotice').querySelector('span').textContent='本页演示 · '+viewerCount(s)+' 位模拟观众，不会进入直播画面';
    $('settings').hidden=!!demo||!s.queuePort;
    if(s.queuePort) $('settings').href='http://127.0.0.1:'+s.queuePort+'/control';
    $('demo').hidden=!!demo||p==='open'||drawing||choosing;
    $('demo').disabled=busy;
    label('monitorName',demo?'演示画面':'直播侧栏');
    label('round','第 '+String(p==='idle'?s.round+1:s.round).padStart(2,'0')+' 轮');
    label('phase',{idle:'待开始',open:'报名中',drawing:'已锁定',choosing:'待点选',result:'已选中'}[p]);
    label('emblemNumber',choosing?s.order.length-1:current);
    $('emblemNumber').style.fontSize=current>=10000?'22px':current>=1000?'26px':current>=100?'31px':'';
    label('emblemUnit',choosing?'可点选':done?'已选中':drawing&&s.effect==='knockout'?'还剩':'已报名');
    const canEdit=(done||p==='idle') && !busy;
    $('keyword').disabled=$('effect').disabled=!canEdit;
    $('hostToggle').disabled=!canEdit;
    $('hostToggle').hidden=choosing;
    $('hostToggle').setAttribute('aria-pressed',String(enterHost));
    label('hostState',done?(enterHost?'下轮开启':'下轮关闭'):(enterHost?'开启':'关闭'));
    $('secondary').hidden=p!=='open'&&!choosing&&!(done&&canRedraw(s));
    $('secondary').disabled=busy||!hasLive;
    $('progress').hidden=!drawing;
    let title='',explain='',action='',note='',allow=true;
    if(p==='idle'){
      title=connected?'准备开场':'等待连接直播间';
      explain=connected?'佩戴本直播间 1 级及以上粉丝团灯牌，发「'+($('keyword').value.trim()||'口令')+'」报名。':s.queuePort?'请启动 BiliQueue 并连接直播间，也可以先点「试一轮」。':'当前为离线模式，点「试一轮」体验抽选。';
      action='开始报名';
      note=enterHost?'主播固定 50% 胜率，获胜后由你手动点选一名观众。':'每位观众每日限中 1 次，北京时间 05:00 重置。';
      allow=connected&&inputValid();
    }else if(p==='open'){
      title='弹幕发「'+s.keyword+'」';
      explain='需本直播间 1 级及以上粉丝团灯牌。'+(viewerCount(s)?'开打时锁定乱斗胜率。':'等待第一位观众报名。');
      action='开打';
      label('secondary','取消本轮');
      allow=viewerCount(s)>0;
      const notices=[];
      if(!connected)notices.push('弹幕断开，现有名单已保留。');
      if(limited)notices.push(limited+' 人今日已中奖，05:00 恢复资格。');
      if(s.unverified)notices.push(s.unverified+' 人暂未核验到灯牌，佩戴后可重发。');
      note=notices.join(' ')||(hasHost(s)?'耐肘王获胜后，由你点选一名观众。':'报名时胜率实时更新，先后顺序和礼物不影响胜率。');
    }else if(drawing){
      title=s.effect==='spotlight'?'正在点名':'最后一人';
      explain='名单已锁定，本次共 '+s.order.length+' 人参与。';
      action='正在揭晓…';allow=false;
      note='结果已抽出，刷新页面不会重新抽取。';
    }else if(choosing){
      title='耐肘王赢了！';
      explain='从本轮名单中点选一位观众，确认后送出帮帮名额。';
      action='去点选观众';
      label('secondary','取消本轮');
      note='未确认前不结算。可搜索昵称或 UID，重名时请核对 UID。';
    }else {
      const winner=s.players[recipientIndex(s)];
      title=winner.name;
      explain=(hostWon(s)?'主播点选':hasHost(s)?'击败了耐肘王':'本轮中选')+' · UID '+winner.uid+' · 乱斗胜率 '+ArenaClient.odds(winner,s.totalWeight);
      action=finished?'重新试玩':'下一轮报名';
      label('secondary','重抽');
      note=finished?'模拟观众均已中奖，可重新开始。':!connected?'请先恢复直播间连接。':canRedraw(s)?'重抽会撤销本次结算并跳过已选中的人。':'已确认本轮名额，可开始下一轮报名。';
      allow=connected&&inputValid();
    }
    if(canEdit&&!inputValid())note='报名口令需要 1 至 8 个字，请勿输入空格。';
    label('title',title);label('explain',explain);
    label('primary',action);label('note',note);
    $('primary').disabled=busy||!hasLive||!allow;
    showList(s,p);
  }
  const link = ArenaClient.watch(view=>{
    actual=view;
    if(!demo){updateStage();drawUI(true);}
  },ok=>{
    healthy=ok;
    if(!demo){
      stage.health(ok);
      warn(ok?'':'本机弹幕程序未连接，正在尝试恢复。');
      drawUI(true);
    }
  });
  setInterval(()=>drawUI(),90);
  $('keyword').addEventListener('input',()=>drawUI(true));

  $('hostToggle').onclick=()=>{
    enterHost=!enterHost;
    drawUI(true);
  };
  function leaveDemo(){
    demo=null;lastStep='';lastRoster='';warn('');updateStage();drawUI(true);link.refresh();
  }
  $('demo').onclick=()=>{
    if(!actual||busy)return;
    warn('');
    demo=ArenaTrial.start(null,{keyword:inputValid()?$('keyword').value.trim():actual.keyword,effect:$('effect').value,host:enterHost},actual.group);
    updateStage();drawUI(true);
  };
  $('leaveDemo').onclick=leaveDemo;
  async function act(action,player) {
    if(busy||!local())return;
    const s=local();
    const options=action==='start'?{keyword:$('keyword').value.trim(),effect:$('effect').value,host:enterHost}
      :action==='choose'?{uid:player.uid}:{};
    busy=true;warn('');drawUI(true);
    try{
      if(action==='choose' && !await confirmAction('确认点选？','将本轮名额给「'+player.name+'」 · UID '+player.uid+'。确认后将计入每日限额。','确认点选'))return;
      if(action==='reset' && s.players.length && !await confirmAction('取消本轮？','本轮报名名单将清空，参与者权重不变。','取消本轮'))return;
      if(action==='redraw' && !demo && !await confirmAction('确认重抽？','跳过「'+s.players[s.order.at(-1)].name+'」，从剩余 '+(s.order.length-1)+' 人中重新抽选。','重抽'))return;
      if(local().token!==s.token||local().runtime!==s.runtime)throw new Error('本轮状态已变化，请核对后再操作。');
      if(demo){
        if(action==='start') demo=ArenaTrial.start(viewerCount(demo)===1?null:demo,options,actual.group);
        else if(action==='draw'||action==='redraw')demo=ArenaTrial.draw(demo);
        else if(action==='choose')demo=ArenaTrial.choose(demo,player.uid);
        else {leaveDemo();return;}
        updateStage();
      }else{
        await link.command(action,options);
      }
    }catch(err){
      warn(err.message||'操作未完成，请检查连接。');
      link.refresh();
    }finally{busy=false;drawUI(true);}
  }
  $('primary').onclick=()=>{
    const p=phase(local());
    if(p==='drawing')return;
    if(p==='choosing'){
      $('findViewer').focus();
      $('findViewer').scrollIntoView({block:'center'});
      return;
    }
    act(p==='open'?'draw':'start');
  };
  $('secondary').onclick=()=>act(phase(local())==='result'?'redraw':'reset');
})();
