import { readFileSync } from 'node:fs';
const sample=JSON.parse(readFileSync(new URL('./guangzhou-journey-routes.json',import.meta.url),'utf8'));
const profiles={walk:'foot',bike:'bike',drive:'car'};
const modes=new Set([...Object.keys(profiles),'metro','bus','transit']);
const point=p=>Array.isArray(p)&&p.length===2&&p.every(Number.isFinite)&&Math.abs(p[0])<=180&&Math.abs(p[1])<=85;
const key=p=>p.map(n=>n.toFixed(6)).join(',');
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
const unavailable=reason=>({status:'unavailable',reason});
const railway=JSON.parse(readFileSync(new URL('./guangzhou-apm-network.json',import.meta.url),'utf8')).edges;
const approxMetres=(a,b)=>Math.hypot((a[0]-b[0])*Math.cos((a[1]+b[1])*Math.PI/360),a[1]-b[1])*111195;
function apmPath(from,to){
 const nearest=xy=>{let winner=null,best=750;for(const edge of railway){const d=approxMetres(xy,edge.path[0]);if(d<=best){winner=edge.from;best=d;}}return winner;};
 const start=nearest(from),end=nearest(to);if(!start||!end||start===end)return null;
 const visited=new Set([start]),queue=[[start,[]]];
 for(const [station,path]of queue){for(const edge of railway){if(edge.from!==station||visited.has(edge.to))continue;const chain=[...path,edge];if(edge.to===end)return chain;visited.add(edge.to);queue.push([edge.to,chain]);}}return null;
}
export function makeRouteReader(get=fetch){
 const cache=new Map(),pending=new Map();let nextSlot=0;
 async function street(mode,from,to){
  const wait=Math.max(0,nextSlot-Date.now());if(wait>5500)return unavailable('busy');nextSlot=Date.now()+wait+1150;
  try{if(wait)await sleep(wait);
    const url=`https://routing.openstreetmap.de/routed-${profiles[mode]}/route/v1/driving/${key(from)};${key(to)}?overview=full&geometries=geojson&steps=false`;
    const r=await get(url,{redirect:'error',signal:AbortSignal.timeout(8500),headers:{'User-Agent':'PlayPair-JourneyPreview/1.0 (+https://play-pair.iridoporth.top)','Accept':'application/json'}});
    if(!r.ok){if(r.status===429)nextSlot=Math.max(nextSlot,Date.now()+Math.min(300,Math.max(5,Number(r.headers?.get('retry-after'))||30))*1000);return unavailable(r.status===429?'busy':'provider');}const data=await r.json();const route=data.routes?.[0],path=route?.geometry?.coordinates;
    if(data.code!=='Ok'||!Array.isArray(path)||path.length<2||path.length>45000||!path.every(point)||!Number.isFinite(route.distance)||route.distance<=0||data.waypoints?.length!==2||data.waypoints.some(p=>!Number.isFinite(p.distance)||p.distance>130))return unavailable('no-matched-path');
    const label={walk:'Mapped footways',bike:'Mapped cycling route',drive:'Mapped driving route'}[mode];
    return {status:'ready',source:'OpenStreetMap · OSRM',parts:[{mode,label,metres:Math.round(route.distance),path}],saved:false};

  }catch{return unavailable('provider');}
 }
 return async function read({mode,from,to}){
  if(!modes.has(mode)||!point(from)||!point(to))return unavailable('invalid');
  const id=[mode,key(from),key(to)].join('|');const featured=sample.legs.find(l=>l.mode===mode&&key(l.from)===key(from)&&key(l.to)===key(to));
  if(featured)return {status:'ready',source:'Saved OpenStreetMap route',parts:featured.parts.map(({mode,label,path,metres})=>({mode,label,path,metres})),saved:true};
  const known=cache.get(id);if(known&&known.until>Date.now())return known.value;
  if(pending.has(id))return pending.get(id);if(pending.size>=4)return unavailable('busy');
  const run=(async()=>{
   if(profiles[mode])return street(mode,from,to);
   const chain=mode==='metro'?apmPath(from,to):null;if(!chain)return unavailable('transit-not-sourced');
   const path=chain.flatMap((e,i)=>i?e.path.slice(1):e.path),names=[chain[0].from,...chain.map(e=>e.to)];
   const rail={mode:'metro',label:'APM line · '+names.join(' → '),metres:chain.reduce((s,e)=>s+e.metres,0),path};
   const parts=[];
   for(const [start,finish,label,stationSide]of [[from,path[0],'Walk to '+names[0]+' station',0],[path.at(-1),to,'Walk from '+names.at(-1)+' station',1]]){
    if(stationSide===1)parts.push(rail);
    if(approxMetres(start,finish)<15)continue;
    const foot=await street('walk',start,finish);if(foot.status!=='ready')return foot;
    parts.push({...foot.parts[0],label});
   }
   return {status:'ready',source:'OpenStreetMap · Guangzhou APM / OSRM',saved:false,parts};
  })().then(value=>{if(cache.size>=180)cache.delete(cache.keys().next().value);cache.set(id,{value,until:Date.now()+(value.status==='ready'?3600000:20000)});return value;}).finally(()=>pending.delete(id));
  pending.set(id,run);return run;
 };
}
export function routeEndpoint(reader){
 return async(req,res,origin)=>{
  const reply=(s,v)=>{res.writeHead(s,{'content-type':'application/json; charset=utf-8','cache-control':'no-store','X-Content-Type-Options':'nosniff'});res.end(JSON.stringify(v));};
  if(req.method!=='POST'||req.headers.origin!==origin||req.headers['x-playpair-route']!=='preview'||req.headers['content-type']?.split(';')[0]!=='application/json')return reply(403,{error:'trip preview required'});
  try{let size=0;const body=[];for await(const chunk of req){size+=chunk.length;if(size>1024)return reply(413,{error:'request too large'});body.push(chunk);}const input=JSON.parse(Buffer.concat(body));if(!input||!modes.has(input.mode)||!point(input.from)||!point(input.to))return reply(400,{error:'invalid route'});return reply(200,await reader(input));}catch{return reply(400,{error:'invalid request'});}
 };
}
