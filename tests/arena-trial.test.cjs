const assert = require('node:assert/strict');
const {test} = require('node:test');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');

// Only the trial sandbox has deterministic random numbers.
function setup(ticket = 0) {
  const context = vm.createContext({crypto: {getRandomValues: a => a.fill(ticket)}});
  context.window = context;
  for (const file of ['arena-client.js', 'arena-trial.js']) {
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web', file), 'utf8'), context);
  }
  return {trial: context.ArenaTrial, client: context.ArenaClient};
}

test('host victory waits for a manual choice even with just one viewer', () => {
  const {trial, client} = setup();
  const open = trial.start(null, {host:true});
  assert.equal(client.viewerCount(open),10);
  assert.equal(open.players[0].weight*2,open.totalWeight);
  assert.equal(client.odds(open.players[0],open.totalWeight),'50%');
  const drawn = trial.draw(open);
  assert.equal(client.phase(drawn,drawn.drawnAt),'drawing');
  assert.throws(()=>trial.choose(drawn,'1'));
  drawn.revealAt=0;
  assert.equal(client.phase(drawn),'choosing');
  assert.equal(client.canRedraw(drawn),false);
  assert.throws(()=>trial.choose(drawn,'host'));
  const done = trial.choose(drawn,'3');
  assert.equal(client.phase(done),'result');
  assert.equal(done.order.at(-1),0);
  assert.equal(done.players[client.recipientIndex(done)].name,'小橘子');
  assert.throws(()=>trial.choose(done,'1'));
  const next = trial.start(done,{host:false});
  assert.equal(client.viewerCount(next),9);
  assert.equal(next.players.some(p=>p.uid==='3'),false);
  assert.equal(next.players[0].weight,24);

  const single = trial.draw({...open,players:open.players.slice(0,2)});
  assert.equal(client.phase(single,single.revealAt),'choosing');
  assert.equal(client.odds(single.players[1],single.totalWeight),'50%');
});

test('a viewer can defeat the host and is excluded on redraw', () => {
  const {trial,client} = setup(89);
  const open = trial.start(null,{host:true});
  assert.equal(open.totalWeight,178);
  const first = trial.draw(open);
  assert.equal(client.hostWon(first),false);
  assert.equal(first.recipient,'1');
  assert.equal(client.phase(first,first.revealAt),'result');
  const second = trial.draw(first);
  assert.equal(second.players[0].weight*2,second.totalWeight);
  assert.equal(second.order.includes(1),false);
  assert.equal(second.totalWeight,140);
  assert.equal(first.players[0].weight,89);
});

test('trial misses follow the same capped progression as live rounds',()=>{
  const {trial} = setup();
  for(const [i,w] of [4,5,7,10,14,19,24,29,34,39,44,49,54,59,60,60].entries()){
    const s = {players:[{uid:'1',misses:i}],previous:[0]};
    assert.equal(trial.start(s,{}).players[0].weight,w);
  }
});
