(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const label = (id,text) => {if ($(id).textContent!==String(text)) $(id).textContent=String(text);};
  const phase = ArenaClient.phase;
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
  function showList(s,p) {
    const n=s.players.length, rolling=p==='drawing', done=p==='result';
    const key=[s.runtime,s.round,s.version,p].join('.');
    if(lastRoster===key)return;
    lastRoster=key;
    const winner=done?s.order.at(-1):-1;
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
    if(done){ids.splice(ids.indexOf(winner),1);ids.unshift(winner);}
    for(const i of ids){
      const pl=s.players[i],row=document.createElement('li');
      const avatar=document.createElement('i'),copy=document.createElement('span');
      const name=document.createElement('b'),uid=document.createElement('small'),mark=document.createElement('em');
      avatar.textContent=Array.from(pl.name)[0]||'·';
      avatar.setAttribute('aria-hidden','true');
      name.textContent=pl.name;
      uid.textContent=demo?'模拟观众':'UID '+pl.uid;
      copy.append(name,uid);
      if(prev.has(i)){row.className='out';mark.textContent='已跳过';}
      else {
        const rate=document.createElement('strong'),detail=document.createElement('small');
        rate.className='chance';
        rate.textContent=ArenaClient.odds(pl,s.totalWeight);
        if(i===winner) row.className='winner';
        detail.textContent=(i===winner?'已选中 · ':'')+'权重 '+pl.weight;
        mark.append(rate,detail);
      }
      row.append(avatar,copy,mark);
      frag.appendChild(row);
    }
    if(appendOnly) $('roster').appendChild(frag);
    else $('roster').replaceChildren(frag);
    $('roster').dataset.key=s.runtime+'/'+s.round+'/'+p;
    if(done) $('roster').scrollTop=0;
    $('blank').hidden=n>0;
    label('blankText',p==='open'?'等待观众发「'+s.keyword+'」报名':'开始报名后，观众的昵称会出现在这里');
    label('count',n+' 人');
    label('odds',n?(rolling||done?'开打时胜率':'实时胜率')+' · 总权重 '+s.totalWeight:'每个账号限报一次');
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
    const n=s.players.length, hasLive=!!demo||healthy;
    const step=[s.runtime,s.token].join(':');
    if(step!==lastStep){
      $('keyword').value=s.keyword;
      $('effect').value=s.effect;
      lastStep=step;
    }
    const pct=drawing?Math.min(1,Math.max(0,(now-s.drawnAt)/(s.revealAt-s.drawnAt))):0;
    if(drawing) $('progress').firstElementChild.style.width=(pct*100)+'%';
    const current=drawing&&s.effect==='knockout'?ArenaStage.alive(s.order.length,pct):done?1:n;
    const stamp=[s.runtime,s.version,p,s.connected,current,healthy,busy].join('/');
    if (!force && lastRender===stamp) return;
    lastRender=stamp;
    document.body.dataset.phase=p;
    const connected=s.connected==='connected';
    const labels={connected:'已连接',connecting:'正在连接',reconnecting:'正在重连',disconnected:'未连接',error:'连接失败'};
    const status=demo?'模拟模式':!healthy?'本机服务已断开':(labels[s.connected]||'未连接')+(s.room?' · '+s.room:'');
    $('connection').classList.toggle('ok',!!demo||healthy&&connected);
    label('connectionText',status);
    $('trialNotice').hidden=!demo;
    $('settings').hidden=!!demo||!s.queuePort;
    if(s.queuePort) $('settings').href='http://127.0.0.1:'+s.queuePort+'/control';
    $('demo').hidden=!!demo||p==='open'||drawing;
    $('demo').disabled=busy;
    label('monitorName',demo?'演示画面':'直播侧栏');
    label('round','第 '+String(p==='idle'?s.round+1:s.round).padStart(2,'0')+' 轮');
    label('phase',{idle:'待开始',open:'报名中',drawing:'已锁定',result:'已选中'}[p]);
    label('emblemNumber',current);
    $('emblemNumber').style.fontSize=current>=10000?'22px':current>=1000?'26px':current>=100?'31px':'';
    label('emblemUnit',done?'已选中':drawing&&s.effect==='knockout'?'还剩':'已报名');
    const canEdit=(done||p==='idle') && !busy;
    $('keyword').disabled=$('effect').disabled=!canEdit;
    $('secondary').hidden=p!=='open'&&!done;
    $('secondary').disabled=busy||!hasLive||done&&s.order.length<=1;
    $('progress').hidden=!drawing;
    let title='',explain='',action='',note='',allow=true;
    if(p==='idle'){
      title=connected?'准备开场':'等待连接直播间';
      explain=connected?'佩戴本直播间 1 级及以上粉丝团灯牌，发「'+($('keyword').value.trim()||'口令')+'」报名。':s.queuePort?'请启动 BiliQueue 并连接直播间，也可以先点「试一轮」。':'当前为离线模式，点「试一轮」体验抽选。';
      action='开始报名';
      note='人数不限，每个账号一次。你点「开打」后按权重抽 1 人。';
      allow=connected&&inputValid();
    }else if(p==='open'){
      title='弹幕发「'+s.keyword+'」';
      explain='需本直播间 1 级及以上粉丝团灯牌。'+(n?'点「开打」锁定胜率，抽选 1 人。':'等第一位观众报名后就能开打。');
      action='开打';
      label('secondary','取消本轮');
      allow=n>0;
      note=!connected?'弹幕已断开，现有名单已保留。重连后可继续报名。':s.unverified?'有 '+s.unverified+' 人暂未核验到粉丝团灯牌，佩戴本直播间的灯牌后可重发口令。':'报名时胜率实时更新。先后顺序和礼物不影响胜率。';
    }else if(drawing){
      title=s.effect==='spotlight'?'正在点名':'最后一人';
      explain='名单已锁定，本次共 '+s.order.length+' 人参与。';
      action='正在揭晓…';allow=false;
      note='结果已抽出，刷新页面不会重新抽取。';
    }else {
      const winner=s.players[s.order.at(-1)];
      title=winner.name;
      explain=(demo?'模拟观众':'UID '+winner.uid)+' · '+s.order.length+' 人参选 · 开打时胜率 '+ArenaClient.odds(winner,s.totalWeight);
      action='下一轮报名';
      label('secondary',s.order.length>1?'重抽':'无人可重抽');
      note=!connected?'请先恢复直播间连接再开始下一轮。':s.order.length>1?'重抽会跳过本轮已经选中的人。下一轮使用新名单。':'本轮没有其他可选的人，下一轮会重新报名。';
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

  // Trial rounds are browser-local, never posted to the live API.
  const trialNames=['北辰','一把就睡','小橘子','半杯柠檬水','山海有归期','夜航星','Breeze_26','咕咕游戏中','月落星河','藏在云里的猫'];
  function trialStart(s,keyword,effect){
    const initial=[9,4,12,4,4,4,4,4,2,1];
    const players=trialNames.map((name,i)=>{
      const pl={name,uid:String(i+1),weight:initial[i],wonLast:initial[i]<4,medalLevel:i+1};
      if(!s?.order?.length)return pl;
      const before=s.players[i];
      if(s.previous.includes(i))return {...before};
      const wonLast=s.order.at(-1)===i;
      return {...before,wonLast,weight:wonLast?(before.wonLast?1:2):Math.min(before.weight+1,12)};
    });
    return {runtime:'trial',version:(s?.version||0)+1,token:String((s?.version||0)+1),
      group:actual.group,connected:'connected',round:(s?.round||0)+1,open:true,order:[],previous:[],
      players,totalWeight:players.reduce((sum,pl)=>sum+pl.weight,0),minMedalLevel:1,unverified:0,
      keyword,effect,drawnAt:0,revealAt:0};
  }
  function trialRandom(limit) {
    const cap=Math.floor(4294967296/limit)*limit;
    let x;do {x=crypto.getRandomValues(new Uint32Array(1))[0];}while(x>=cap);
    return x%limit;
  }
  function trialDraw(s) {
    const previous=s.order.length?[...s.previous,s.order.at(-1)]:[];
    const order=s.players.map((_,i)=>i).filter(i=>!previous.includes(i));
    const totalWeight=order.reduce((sum,i)=>sum+s.players[i].weight,0);
    let ticket=trialRandom(totalWeight);
    const winner=order.findIndex(i=>(ticket-=s.players[i].weight)<0);
    order.push(order.splice(winner,1)[0]);
    for(let i=order.length-2;i>0;i--){
      const j=trialRandom(i+1);[order[i],order[j]]=[order[j],order[i]];
    }
    const drawnAt=Date.now();
    return {...s,order,previous,totalWeight,open:false,drawnAt,revealAt:drawnAt+(order.length>1?5000:0),version:s.version+1,token:String(s.version+1)};
  }
  function leaveDemo(){
    demo=null;lastStep='';lastRoster='';warn('');updateStage();drawUI(true);link.refresh();
  }
  $('demo').onclick=()=>{
    if(!actual||busy)return;
    warn('');
    demo=trialStart(null,inputValid()?$('keyword').value.trim():actual.keyword,$('effect').value);
    updateStage();drawUI(true);
  };
  $('leaveDemo').onclick=leaveDemo;
  async function act(action) {
    if(busy||!local())return;
    const s=local();
    const options=action==='start'?{keyword:$('keyword').value.trim(),effect:$('effect').value}:{};
    busy=true;warn('');drawUI(true);
    try{
      if(action==='reset' && s.players.length && !await confirmAction('取消本轮报名？','本轮报名名单将清空，参与者权重不变。','取消本轮'))return;
      if(action==='redraw' && !demo && !await confirmAction('确认重抽？','跳过「'+s.players[s.order.at(-1)].name+'」，从剩余 '+(s.order.length-1)+' 人中重新抽选。','重抽'))return;
      if(local().token!==s.token||local().runtime!==s.runtime)throw new Error('本轮状态已变化，请核对后再操作。');
      if(demo){
        if(action==='start') demo=trialStart(demo,options.keyword,options.effect);
        else if(action==='draw'||action==='redraw')demo=trialDraw(demo);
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
    act(p==='open'?'draw':'start');
  };
  $('secondary').onclick=()=>act(phase(local())==='result'?'redraw':'reset');
})();
