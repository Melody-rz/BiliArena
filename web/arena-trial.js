(() => {
  'use strict';
  // A separate, browser-only session. No calls to the live command API.
  const names=['北辰','一把就睡','小橘子','半杯柠檬水','山海有归期','夜航星','Breeze_26','咕咕游戏中','月落星河','藏在云里的猫'];
  function weight(misses) {
    const steps=Math.min(5,misses);
    return Math.min(60,4+steps*(steps+1)/2+5*(misses-steps));
  }
  function start(s,{keyword,effect,host},group) {
    const skipped=new Set(s?.previous);
    const players=[];
    let totalWeight=0;
    if(host)players.push({name:'耐肘王',uid:'host',host:true,weight:0});
    const pool=s?.players || names.map((name,i)=>({
      name,uid:String(i+1),misses:[5,0,8,0,2,0,0,0,1,0][i],medalLevel:i+1
    }));
    pool.forEach((before,i)=>{
      if(before.host || before.uid===s?.recipient)return;
      const misses=before.misses+Number(!!s&&!skipped.has(i));
      const player={...before,misses,weight:weight(misses)};
      players.push(player);
      totalWeight+=player.weight;
    });
    if(host){players[0].weight=totalWeight;totalWeight*=2;}
    const version=(s?.version||0)+1;
    return {runtime:'trial',version,token:String(version),group,connected:'connected',
      round:(s?.round||0)+1,open:true,order:[],previous:[],players,totalWeight,
      minMedalLevel:1,unverified:0,limited:0,keyword,effect,recipient:'',
      startedAt:Date.now(),drawnAt:0,revealAt:0};
  }

  function random(limit) {
    const cap=Math.floor(4294967296/limit)*limit;
    let x;
    do {x=crypto.getRandomValues(new Uint32Array(1))[0];} while(x>=cap);
    return x%limit;
  }
  function draw(s) {
    const previous=s.order.length?[...s.previous,s.order.at(-1)]:[];
    const players=s.players.map(p=>({...p}));
    const order=players.map((_,i)=>i).filter(i=>!previous.includes(i));
    let totalWeight=order.reduce((sum,i)=>sum+(players[i].host?0:players[i].weight),0);
    if(!totalWeight)throw new Error('没有可参赛的模拟观众');
    if(ArenaClient.hasHost(s)){players[0].weight=totalWeight;totalWeight*=2;}
    let ticket=random(totalWeight);
    const winner=order.findIndex(i=>(ticket-=players[i].weight)<0);
    order.push(order.splice(winner,1)[0]);
    for(let i=order.length-2;i>0;i--){
      const j=random(i+1);
      [order[i],order[j]]=[order[j],order[i]];
    }
    const drawnAt=Date.now(), victor=players[order.at(-1)];
    return {...s,players,order,previous,totalWeight,open:false,
      recipient:victor.host?'':victor.uid,drawnAt,revealAt:drawnAt+(order.length>1?5000:0),
      version:s.version+1,token:String(s.version+1)};
  }
  function choose(s,uid) {
    if(ArenaClient.phase(s)!=='choosing'||!s.order.some(i=>!s.players[i].host&&s.players[i].uid===uid)){
      throw new Error('请从本轮模拟观众中点选');
    }
    return {...s,recipient:uid,version:s.version+1,token:String(s.version+1)};
  }
  window.ArenaTrial={start,draw,choose};
})();
