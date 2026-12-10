// Exports game data from the client bundle's own runtime, so the Go backend uses exactly the client's
// maps, monsters, spawn tables, class stats and EXP curve instead of a hand-copied (and drifting) version.
// Loads the page in headless chromium with app.js patched to expose bundle-scope values on window.
// Usage: node tools/extract-data.mjs   (apps/client/server.mjs must be running on BASE, default :8080; needs chromium)
// Writes apps/backend/data/game.json and the client-computed test vectors in apps/backend/data/testdata/.
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const BASE = process.env.BASE || "http://127.0.0.1:8080";
const ROOT = fileURLToPath(new URL("..", import.meta.url));
const OUT = `${ROOT}apps/backend/data/game.json`;
const VECTORS = `${ROOT}apps/backend/data/testdata/client_vectors.json`;
// Top-level declaration in the bundle's IIFE: a statement placed before it can see every top-level binding.
// Rename here if a new build minifies these differently (check with grep on apps/client/site/app/app.js).
const HOOK = "function I0(e){";
const EXPOSE = "window.__ml={comp:()=>JSON.parse(JSON.stringify({pets:Object.fromEntries(Object.entries(on).map(([k,v])=>{const {colors,shape,...r}=v;return [k,r]})),mounts:Object.fromEntries(Object.entries(cs).map(([k,v])=>{const {colors,shape,...r}=v;return [k,r]})),tierMuls:LC,flatTop:S5,grades:S2,tierNeed:Mb,feedExp:aie,offKind:tie,expShare:VPe,maxPets:sie,maxLevel:Yo,tierCap:Z4,divineTier:Sb,maxTier:hp,regradeAp:e3,expBonus:Qoe,nameRe:nie.source,noMountKinds:vW,exHours:q8e,exSlots:dta,exSlot3:are,wbDrop:C2,wbReach:Sz,wbRar:vT,slotStats:MW,expNext:Array.from({length:Yo+1},(_,l)=>l<1?0:T5(l)),skills:Em,order:Object.keys(on),groundMounts:Gz,groundDrop:jz,flyDrops:S3})),pets:()=>({kinds:Object.keys(on).filter((k)=>!on[k].divine),divine:Q4}),souls:()=>JSON.parse(JSON.stringify({types:di,names:_p,tiers:Tp,maxLevel:Yu,essence:Qh,stats:Wb,statNames:SOe,caps:h_,main:f9,roll:g$,combineN:p_,combineUp:w9,dismantle:Gde,setMin:b9,setStep:k9,setRadius:OOe,setFair:COe,setIcdMs:BOe,setNames:IOe,pvpMul:AOe,berserkerMs:DOe})),zone:(z)=>I0(z),te:()=>te,qr:()=>qr,fe:()=>fe,Ve:()=>Ve,up:(j,l,w)=>up(j,l,w),AC:(l)=>AC(l),G4:()=>G4,du:()=>du," +
  "items:()=>({list:Go,stats:Cm,aff:Yh,affRange:B5,rarMul:Pz,affCount:wT,slotMul:gle,affSlotMul:ple,round2:cBe," +
  "upMul:yle,divine:Tc,setFrom:Wz,maxIlvl:Oz,slots:$r,loot:H5,goldMul:x3,scrollChance:TT,potions:xT,potionCdMs:vl," +
  "rageFromPotion:Iz,bagSize:Bd,sets:fle,merchantRange:Dz,essenceChance:_T,setDefs:JSON.parse(JSON.stringify(Ls)),classes:kr,divineLevels:T3,divineRaidChance:Uz," +
  "essences:{always:AT,banded:Lz.map((i)=>({id:i,band:on[i.slice(4)].band}))}}),vr:(z)=>vr(z),y3:(r,b,l,n)=>y3(r,b,l,n)," +
  "journal:()=>JSON.parse(JSON.stringify({kinds:jb.map(({name,...k})=>k),per:J5,gold:Nde,stones:Ede,exp:Mme,tiers:cb,login:V3,ach:Fb.map((a)=>({id:a.id,name:a.name,counter:a.counter,n:a.n,bonus:a.title?a.title.bonus:null})),counters:yde,maxCounters:fOe," +
  "goalPool:T0e,goalReward:jV,goalsPerWeek:yO,gmPool:Qz.map(({name,...k})=>k),gmPerDay:Pb,gmPoints:vo.mission,entries:Dm,codexSets:W2,codexBonus:o_,omens:sF.map((o)=>({id:o.id,when:o.when})),omenFx:e8e})), " +
  "rift:()=>JSON.parse(JSON.stringify({minLevel:Jb,topFloor:so,floorMs:xV,breakMs:YIe,top:XIe,partyMax:J_,checkpoint:X_,bossEvery:cO,types:QIe,bosses:ZIe,floors:Array.from({length:so},(_,i)=>{const f=i+1;return {lv:Xb(f),g:Q_(f),ess:SV(f),mul:JIe(f),types:eLe(f)}}),gold:{lo:H5.normal.gold[0],hi:H5.normal.gold[1],mul:x3},drift:{minLevel:Sp,waves:xl,waveMs:dOe,swiftMs:hde,bossEvery:cOe,group:sp,mods:Object.keys(hOe),top:bde}})), " +
  "riftVec:()=>{const out={rift:[],drift:[],pay:[]};for(const l of [1,20,45,60,100,150,200])for(const k of [1,2,8,20,40])out.rift.push({l,k,v:d_e(k,l)});" +
  "for(const l of [1,15,45,60,100,150,200])for(const m of [[],['horde'],['hp','atk'],['swift','halfheal']])for(const k of [1,2,3])out.drift.push({l,k,m,v:c_e(k,l,m)});" +
  "for(const l of [1,29,30,60,100,150])for(let w=0;w<=15;w++)out.pay.push({l,w,v:gde(w,l)});return out}, " +
  "journalVec:()=>{const out={missions:[],rewards:[],chests:[],goals:[],gm:[],omen:[]};const cx=(l)=>({level:l,rune:true,pet:true,trial:true});" +
  "for(const l of [1,10,25,30,60,100,150,200]){for(const p of Rb){for(let at=1;at<=36;at+=7){const b=p==='daily'?20000:p==='weekly'?2900:600;out.missions.push({p,at:b+at,l,ids:kOe[p](b+at,cx(l))})}out.chests.push({p,l,v:m_(p,l)});for(const k of jb)out.rewards.push({p,l,k:k.kind,v:u_(p,l,k.kind)})}}" +
  "for(let g=1;g<=30;g++){for(const w of [2900,2901,2902])out.goals.push({g,w,ids:yLe(g,w).map((x)=>x.id)});for(const d of [20000,20001])out.gm.push({g,d,ids:Zz(g,d).map((x)=>x.id)})}" +
  "for(let d=19000;d<19060;d++)out.omen.push(r8e(d*86400000).id);return out}," +
  "wBe:(r,l,e,j)=>wBe(r,l,e,j),dT:(z,x,y)=>dT(z,x,y),skillsData:()=>({y2,b5,H8,stages:Am.length}),quests:()=>JSON.parse(JSON.stringify(em)),abilities:()=>JSON.parse(JSON.stringify(vc.map(({fx,...k})=>k))),statuses:()=>JSON.parse(JSON.stringify(Fn)),abilityRules:()=>({elements:BPe,asc:{level:yo,stage:j4,milestones:k2,paths:MR.map(e=>({id:e.id,job:e.job,name:e.name,ult:e.ult,mul:e.mul??{},add:e.add??{}})),masteryStats:d5,masteryPer:S8,ultMax:mp,ultPerHit:g7e,ultPerHurt:b7e,ultPerKill:k7e},fusionLevel:Wu,fusionRuneLevel:yc,classRuneJobs:foe,runeShop:Tx,runeMaxLevel:B0,runeXpPerCast:IPe,runeLevelScale:OC,runeXp:Array.from({length:B0+1},(_,i)=>Y4(i)),rankScale:BC,gcdMs:dW,clericHeal:iW,stageLevels:Am,ragePerHit:lPe,ragePerHitTaken:uPe,combatTimeoutMs:U8}),awakened:(id,b)=>{const d=IR(pC(Ft[id],b));const {fx,...k}=d;return JSON.parse(JSON.stringify(k))},awakenKinds:()=>C7e,combos:()=>({list:JSON.parse(JSON.stringify(toe)),level:v8,windowMs:x8}),auras:()=>({list:JSON.parse(JSON.stringify(y5)),range:aW,tickMs:PPe}),awakenCost:{essence:db},life:()=>({empty:JSON.parse(JSON.stringify(fce())),profs:G9,maxLevel:tw,mats:ci,recipes:Fde,forge:$b,foods:Kh,proof:Ap,home:{seeds:qb,furn:Vb,rect:T_,max:cce,plots:tq,plotTiles:_qe,growMs:ix,restMs:gDe,restEvery:nq},season:{gain:bDe,levels:Zu,xp:Bp,ms:rq,rewards:Array.from({length:Zu},(_,i)=>C_(i+1))},cosmetics:{dyes:JSON.parse(JSON.stringify(Vu)),pieces:bT.map(({rig,...k})=>k),auras:JSON.parse(JSON.stringify(Lm)),bless:Gd,bossFamily:Pla}}),effective:(id,b)=>{const d=pC(Ft[id],b);const {fx,...k}=d;return JSON.parse(JSON.stringify(k))},questRules:()=>({maxActive:mx,dailyMax:nf,repTiers:zl,repCap:I_,factions:D_}),J2:(q,st,l,rep,now,job)=>J2(js[q],st,l,rep,now,job),v5:(t,l,s)=>v5(t,l,s),J4:(j,l,b,i,s)=>J4(j,l,b,i,s),mentor:()=>({shop:JSON.parse(JSON.stringify(_re))}),fshop:()=>({factions:X2.map(f=>({id:f.id,region:f.region,shop:f.shop})),zones:Object.fromEntries(Object.keys(te).filter(z=>te[z].town&&cx[z]).map(z=>[z,{faction:cx[z],shop:L_(z)}])),tiers:Dce,scrollTiers:Ice,gifts:Sq}),travel:()=>({gated:ct,interactRange:sw,tpArrive:Mea,nodeTier:q2,nodeCdMs:iq,townRadius:P5,eldoriaWalls:{wx:Mc.wx,wy:Mc.wy}}),j5:(i)=>j5(i),Sle:(eq)=>Sle(eq),wp:(i)=>wp(i),G5:(i,j,l)=>G5(i,j,l),zz:(s)=>zz(s),autoDefaults:()=>PLe({}),season:()=>JSON.parse(JSON.stringify({ladders:nA,top:dLe,rewards:Array.from({length:10},(_,i)=>rA(i+1)),pets:kO})),siege:()=>({everyMs:rf,ms:Q2,level:Y0,radius:J9,exp:hx,drop:fx,presenceS:Yz,zones:[...Kb],banner:{tx:Rn(qh.boss.tx),ty:Rn(qh.boss.ty)}}),worldBosses:()=>({list:JSON.parse(JSON.stringify(Xo)),hpMul:hme,rewardsPerDay:xo}),raid:()=>({bosses:JSON.parse(JSON.stringify(Z2)),level:ek,min:jq,max:G_,zone:sIe}),guild:()=>({gp:vo,donateGold:D2,missionsPerDay:Pb,eventPerDay:BT,shop:I2.map(i=>({id:i.id,limit:i.limit,lines:Array.from({length:G4+1},(_,l)=>l<1?null:[...i.item(l),i.price(l)])})),banner:{item:W5,ms:eU,expPct:EB},buildings:nk,buildingInfo:eO,buildingMax:Kq,buildCost:d0e,tierCost:m0e,tiers:xx,levelsPerTier:Yq,pointsPerLevel:aO,killPoints:gIe,maxLevel:kIe,expToNext:Array.from({length:kIe+1},(_,l)=>l<1?0:pIe(l)),capacity:Array.from({length:kIe+1},(_,l)=>l<1?0:bIe(l)),perms:i0e}),dungeons:()=>{const out={list:JSON.parse(JSON.stringify(Vr)),order:R3,difficulty:JSON.parse(JSON.stringify(Ku)),armageddonLevel:q5,armageddonBossLevel:UB,maxPlayers:F9e,lockNoteMs:R9e,closeMs:W9e,emptyMs:z9e,gatherRange:U9e,readyMs:$9e,bossRoom:al,maps:{}};for(const k of Object.values(Vr)){const z=k.zone;out.maps[z]={rooms:JSON.parse(JSON.stringify(yl(z))),seal:tT(z),gate:dCe(z),respawn:[0,1,2,3,4].map(i=>cCe(z,i))}}return out}};";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const bundle = readFileSync(`${ROOT}apps/client/site/app/app.js`, "utf8");
if (bundle.split(HOOK).length !== 2) throw new Error(`hook "${HOOK}" must occur exactly once in app.js`);
const patched = bundle.replace(HOOK, EXPOSE + HOOK);

// Runs in the page: everything the backend needs, as plain JSON.
const COLLECT = `(() => {
  const ml = window.__ml, te = ml.te(), Ve = ml.Ve(), maxLevel = ml.G4();
  const zones = {}, failed = [];
  for (const id of Object.keys(te)) {
    let m; try { m = ml.zone(id); } catch (e) { failed.push(id + ": " + e.message); continue; }
    let s = ""; for (const b of m.tiles) s += String.fromCharCode(b);
    const d = m.def;
    zones[id] = { id, name: d.name, kind: d.kind ?? "field", level: d.level, w: m.w, h: m.h, spawn: d.spawn,
      town: d.town ?? null, sanctuary: d.sanctuary ?? null, depth: d.depth ?? null, safe: d.safe ?? null,
      portals: d.portals ?? [], gates: d.gates ?? [], tiles: btoa(s) };
  }
  const jobs = {};
  for (const [id, j] of Object.entries(Ve)) {
    const weapons = (j.weapons ?? [{}]).map((_, w) => {
      const rows = [];
      for (let l = 1; l <= maxLevel; l++) rows.push(ml.up(id, l, w));
      return rows;
    });
    jobs[id] = { id, name: j.name, resource: j.resource, weapons };
  }
  const expNext = [0];
  for (let l = 1; l <= maxLevel; l++) expNext.push(ml.AC(l));
  const blocking = ml.du().map((v, i) => v ? i : -1).filter((i) => i >= 0);
  const it = ml.items();
  const merchants = {};
  for (const id of Object.keys(zones)) {
    const m = (ml.vr(id) ?? []).filter((o) => o.kind === "merchant").map((o) => ({ x: o.x, y: o.y }));
    if (m.length) merchants[id] = m;
  }
  const items = { ...it, list: JSON.parse(JSON.stringify(it.list)), merchants };
  // Every zone's NPCs and objects (waykeepers, merchants, quest givers, caches...), id/kind/name/position.
  const objects = {};
  for (const id of Object.keys(zones)) {
    objects[id] = (ml.vr(id) ?? []).map((o) => ({ id: o.id, kind: o.kind, name: o.name ?? "", x: o.x, y: o.y, ...(o.res ? { res: o.res, tier: ml.travel().nodeTier[o.res] ?? 1 } : {}) }));
  }
  const travel = ml.travel();
  // Skills: each class's tree, evolutions (y2), talent slots (b5) and options per class (H8), and the
  // skill points each tier grants by level and stage (v5), so the server never re-derives the curve.
  const sd = ml.skillsData();
  const skills = { classes: {}, evolutions: sd.y2.map((e) => ({ id: e.id, job: e.job, parent: e.parent, maxRank: e.maxRank, mod: e.mod })),
    talents: sd.b5.map((t, i) => ({ level: t.level, options: Object.fromEntries(Object.keys(Ve).map((j) => [j, (sd.H8[j]?.[i] ?? []).length])) })),
    points: [] };
  for (const [id, j] of Object.entries(Ve)) {
    skills.classes[id] = j.skills.map((k) => ({ id: k.id, name: k.name, maxRank: k.maxRank, level: k.level, tier: k.tier, type: k.type,
      requires: k.requires ?? [] }));
  }
  for (let tier = 1; tier <= sd.stages; tier++) {
    const byStage = [];
    for (let stage = 1; stage <= sd.stages; stage++) {
      const row = [0];
      for (let l = 1; l <= maxLevel; l++) row.push(ml.v5(tier, l, stage));
      byStage.push(row);
    }
    skills.points.push(byStage);
  }
  // Test vectors for the town check (the client's dT), on a grid around every town.
  const inTown = [];
  for (const [id, z] of Object.entries(zones)) {
    if (!z.town) continue;
    for (let dy = -20; dy <= 20; dy += 3) for (let dx = -20; dx <= 20; dx += 3) {
      const x = (z.town.tx + dx) * 32 + 7, y = (z.town.ty + dy) * 32 + 21;
      inTown.push([id, x, y, ml.dT(id, x, y)]);
    }
  }

  // Test vectors: the client's own answers for the item rules the Go port must reproduce. Each case records
  // the random numbers it consumed, so the Go test replays exactly the same rolls.
  let seed = 12345;
  const next = () => { seed = (seed * 1103515245 + 12345) % 2147483648; return seed / 2147483648; };
  const taped = () => { const tape = []; return { tape, rng: () => { const v = next(); tape.push(v); return v; } }; };
  const equip = it.list.filter((d) => d.kind === "equip" && !d.unique);
  const rolls = [];
  for (let i = 0; i < 60; i++) {
    const { tape, rng } = taped();
    const base = equip[(i * 7) % equip.length].id, ilvl = 1 + (i * 13) % 200, rar = i % 6;
    const item = ml.y3(rng, base, ilvl, rar);
    rolls.push({ tape, base, ilvl, rar, item, stats: ml.j5(item), price: ml.wp(item) });
  }
  const loots = [];
  const jobIds = Object.keys(Ve);
  for (let i = 0; i < 60; i++) {
    const { tape, rng } = taped();
    const level = 1 + (i * 11) % 150, elite = i % 4 === 0, job = jobIds[i % jobIds.length];
    loots.push({ tape, level, elite, job, out: ml.wBe(rng, level, elite, job) });
  }
  const gear = rolls.slice(0, 12).map((r) => r.item);
  const eq = {};
  for (const g of gear) { const slot = it.list.find((d) => d.id === g.base).slot; if (!eq[slot]) eq[slot] = g; }
  const checks = rolls.slice(0, 30).map((r, i) => ({ item: r.item, job: jobIds[i % jobIds.length], level: 1 + (i * 17) % 200,
    why: ml.G5(r.item, jobIds[i % jobIds.length], 1 + (i * 17) % 200) }));
  const setNames = ["a", "uid-1", "x9f3", "longsword17"].map((s) => ({ s, set: ml.zz(s) }));
  // The client's learn check (J4) on random builds: ids from every kind (skill, evolution, talent, bogus).
  function learnCases() {
    const out = [];
    const jobsList = Object.keys(Ve);
    for (let i = 0; i < 400; i++) {
      const job = jobsList[i % jobsList.length], level = 1 + Math.floor(next() * 200), stage = 1 + Math.floor(next() * 3);
      const tree = skills.classes[job], evo = skills.evolutions.filter((e) => e.job === job);
      const build = { skills: {} };
      for (const k of tree) if (next() < 0.4) build.skills[k.id] = 1 + Math.floor(next() * k.maxRank);
      for (const e of evo) if (next() < 0.2) build.skills[e.id] = 1 + Math.floor(next() * e.maxRank);
      if (next() < 0.3) build.skills["talent.1"] = 1 + Math.floor(next() * 3);
      const r = next();
      const pool = r < 0.6 ? tree.map((k) => k.id) : r < 0.85 ? (evo.length ? evo.map((e) => e.id) : ["nope"])
        : r < 0.97 ? ["talent.1.1", "talent.1.2", "talent.2.3", "talent.9.1", "talent.1.9"] : ["nope", "awake.x"];
      const id = pool[Math.floor(next() * pool.length)];
      out.push({ job, level, stage, build: JSON.parse(JSON.stringify(build)), id, why: ml.J4(job, level, build, id, stage) });
    }
    return out;
  }
  // The client's evolution modifiers (pC) on skills with random evolution ranks.
  // The client's awakening (IR after pC) on every active class skill, half with a random evolution.
  function awakenCases() {
    const out = [];
    for (const a of ml.abilities().filter((a) => a.kind === "skill" && a.job)) {
      const evo = skills.evolutions.filter((e) => e.parent === a.id);
      const build = { skills: { [a.id]: 1 } };
      if (evo.length && next() < 0.5) {
        const e = evo[Math.floor(next() * evo.length)];
        build.skills[e.id] = 1 + Math.floor(next() * e.maxRank);
      }
      out.push({ id: a.id, build, want: ml.awakened(a.id, build) });
    }
    return out;
  }
  function effectiveCases() {
    const out = [];
    for (const e of skills.evolutions) {
      const rank = 1 + Math.floor(next() * e.maxRank);
      const build = { skills: { [e.parent]: 1, [e.id]: rank } };
      out.push({ id: e.parent, build, want: ml.effective(e.parent, build) });
    }
    return out;
  }
  // The client's accept check (J2) on random quest logs, reputations and days.
  function acceptCases() {
    const out = [], list = quests.list, jobsList = Object.keys(Ve), now = 1_765_000_000_000, today = Math.floor(now / 864e5);
    const pickQ = () => list[Math.floor(next() * list.length)];
    for (let i = 0; i < 600; i++) {
      const st = { active: {}, done: {} };
      const nActive = next() < 0.1 ? 15 : Math.floor(next() * 5);
      for (let k = 0; k < nActive; k++) st.active[pickQ().id] = { p: [] };
      const nDone = Math.floor(next() * 40);
      for (let k = 0; k < nDone; k++) st.done[pickQ().id] = { n: 1, day: next() < 0.5 ? today : today - 1 };
      if (next() < 0.2) for (const q of list.filter((q) => q.type === "daily").slice(0, 10)) st.done[q.id] = { n: 1, day: today };
      const rep = {};
      for (const f of Object.keys(ml.questRules().factions)) if (next() < 0.5) rep[f] = Math.floor(next() * 12000);
      const q = next() < 0.3 ? list.filter((x) => x.rep || x.type === "daily" || x.type === "class")[Math.floor(next() * 200)] ?? pickQ() : pickQ();
      const job = jobsList[i % jobsList.length], level = 1 + Math.floor(next() * 200);
      out.push({ q: q.id, st, level, rep, now, job, why: ml.J2(q.id, JSON.parse(JSON.stringify(st)), level, rep, now, job) });
    }
    return out;
  }
  const quests = { ...ml.questRules(), list: ml.quests() };
  const vectors = { journal: ml.journalVec(), rift: ml.riftVec(), rolls, loots, gear: { eq, stats: ml.Sle(eq) }, checks, setNames,
    learn: learnCases(), effective: effectiveCases(), awaken: awakenCases(), accept: acceptCases(), inTown, sell: ["hp_potion", "mana_potion", "upgrade_stone"].map((b) => ({ base: b, price: ml.wp({ base: b, qty: 1 }) })) };

  const life = ml.life();
  const abilities = { ...ml.abilityRules(), awakenKinds: ml.awakenKinds(), combos: ml.combos(), auras: ml.auras(), awakenCost: ml.awakenCost, list: ml.abilities(), statuses: ml.statuses() };
  return { worldBosses: ml.worldBosses(), season: ml.season(), siege: ml.siege(), raid: ml.raid(), dungeons: ml.dungeons(), maxLevel, blocking, expNext, jobs, auto: ml.autoDefaults(), monsters: ml.fe(), spawns: ml.qr(), zones, items, objects, travel, mentor: ml.mentor(), fshop: ml.fshop(), skills, quests, abilities, life, guild: ml.guild(), souls: ml.souls(), pets: ml.pets(), comp: ml.comp(), journal: ml.journal(), rift: ml.rift(), vectors, failed };
})()`;

const profile = mkdtempSync(join(tmpdir(), "mythlore-data-"));
const port = 9800 + Math.floor(Math.random() * 100);
const chrome = spawn(process.env.CHROME || "chromium", ["--headless=new", `--remote-debugging-port=${port}`,
  `--user-data-dir=${profile}`, "--no-first-run", "about:blank"], { stdio: "ignore" });

let ws;
try {
  let target;
  for (let i = 0; i < 50 && !target; i++) {
    await sleep(200);
    target = await fetch(`http://127.0.0.1:${port}/json/list`).then((r) => r.json()).then((l) => l.find((t) => t.type === "page")).catch(() => null);
  }
  if (!target) throw new Error("chromium did not start");
  ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  let nextId = 1;
  const waiters = new Map();
  const send = (method, params = {}) => new Promise((r) => { const id = nextId++; waiters.set(id, r); ws.send(JSON.stringify({ id, method, params })); });
  ws.onmessage = (m) => {
    const msg = JSON.parse(m.data);
    if (msg.id && waiters.has(msg.id)) { waiters.get(msg.id)(msg); waiters.delete(msg.id); return; }
    if (msg.method === "Fetch.requestPaused") {
      send("Fetch.fulfillRequest", { requestId: msg.params.requestId, responseCode: 200,
        responseHeaders: [{ name: "content-type", value: "text/javascript" }], body: Buffer.from(patched).toString("base64") });
    }
  };
  await send("Fetch.enable", { patterns: [{ urlPattern: "*/app/app.js*" }] });
  await send("Page.navigate", { url: BASE + "/" });
  await sleep(3000);

  const r = await send("Runtime.evaluate", { expression: COLLECT, returnByValue: true });
  const data = r.result?.result?.value;
  if (!data) throw new Error(JSON.stringify(r.result?.exceptionDetails?.exception?.description ?? r).slice(0, 500));
  const { failed, vectors, ...game } = data;
  writeFileSync(OUT, JSON.stringify(game) + "\n");
  writeFileSync(VECTORS, JSON.stringify(vectors) + "\n");
  console.log(`wrote ${OUT}: ${Object.keys(game.zones).length} zones, ${Object.keys(game.monsters).length} monsters, ` +
    `${Object.keys(game.jobs).length} jobs, max level ${game.maxLevel}`);
  if (failed.length) console.log(`zones skipped (generator needs extra context):\n  ${failed.join("\n  ")}`);
} finally {
  ws?.close();
  chrome.kill();
  await sleep(300);
  rmSync(profile, { recursive: true, force: true });
}
