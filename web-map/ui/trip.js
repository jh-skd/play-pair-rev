import {displayPosition} from './datum.js';
import {tripParents} from './trip-parents.js';
let parentOrigin=null, loadFailed=false;
try { const origin=new URL(document.referrer).origin; if (tripParents.includes(origin)) parentOrigin=origin; } catch { /* With no referrer, bind on the parent's hello. */ }
const output=document.querySelector('output'), canvas=document.querySelector('#canvas');
const tell=(kind,extra={})=>parentOrigin && parent!==window && parent.postMessage({channel:'pp-map-v1',kind,...extra},parentOrigin);
let map, markers=[], key='', camera=-1, first=true, touched=false;
const valid=p=>Array.isArray(p)&&p.length===2&&p.every(Number.isFinite)&&Math.abs(p[0])<=180&&Math.abs(p[1])<=85;
for(const name of ['pointerdown','wheel','keydown'])canvas.addEventListener(name,()=>{touched=true},{passive:true});
function fit(){if(markers.length)map.setFitView(markers.map(m=>m.marker),true,[32,32,32,32],15);}
// Journey previews get their own overlays in their own iframe. No trip documents,
// account or provider credentials cross this bridge, only display pins and order.
let film, tilesReady=false;
function journeyLayer() {
 const styles={walk:{color:'#26735a',dash:true,icon:'walk'},bike:{color:'#27745b',icon:'bike'},drive:{color:'#824d2c',icon:'car'},metro:{color:'#245a9c',icon:'train'},bus:{color:'#365d95',icon:'bus'},transit:{color:'#365d95',icon:'bus'}};
 // Icons are our fixed local markup; itinerary/provider strings never enter innerHTML.
 const glyph={walk:'<circle cx="13" cy="4" r="1.6"/><path d="m8 12 3-5 4 1 2.5 4M12 8l-2 7 4 3 2 4M10 15l-4 6"/>',bike:'<circle cx="5.5" cy="17" r="4"/><circle cx="18.5" cy="17" r="4"/><path d="m6 17 5-8 3 8H6m7-11h3l3 11M8 9h4"/>',car:'<path d="m3 13 2-6h14l2 6v6H3zM3 13h18M6 18v2m12-2v2m-12-5h2m8 0h2"/>',train:'<rect x="5" y="3" width="14" height="15" rx="3"/><path d="M6 10h12M12 4v6M8 15h1m6 0h1M8 18l-2 3m10-3 2 3m-10-1h8"/>',bus:'<rect x="3.5" y="4" width="17" height="15" rx="2.5"/><path d="M4 12h16M12 5v7M7 15h1m8 0h1M6 19v2m12-2v2"/>'};
 let signature='',serial=-1,lastSelected=null,originOfScene=null,userMoved=false,points=new Map(), tracks=[], lines=[];
 let vehicle=null,label=null,ink=[],flight=null,frame=0,partIndex=-1;
 function clearFlight(){cancelAnimationFrame(frame);frame=0;flight=null;}
 function clearInk(){if(ink.length)map.remove(ink.filter(Boolean));ink=[];if(vehicle)map.remove(vehicle);vehicle=label=null;partIndex=-1;}
 const coord=v=>Array.isArray(v)?v:[v.getLng(),v.getLat()];
 const dx=(a,b)=>((a-b+540)%360)-180;
 const interpolate=(a,b,t)=>[((a[0]+dx(b[0],a[0])*t+540)%360)-180,a[1]+(b[1]-a[1])*t];
 const length=(a,b)=>Math.hypot(dx(b[0],a[0])*Math.cos((a[1]+b[1])*Math.PI/360),b[1]-a[1])*111195;
 function prepare(t){
  if(!points.has(t.from)||!points.has(t.to)||!Array.isArray(t.parts)||!t.parts.length||t.parts.length>30)return null;
  const parts=[];let total=0;
  for(const p of t.parts){if(!Object.hasOwn(styles,p.mode)||!Array.isArray(p.path)||p.path.length<2||p.path.length>45000||!p.path.every(valid))return null;
   const path=p.path.map(v=>displayPosition(...v)), sum=[0];for(let n=1;n<path.length;n++)sum.push(sum[n-1]+length(path[n-1],path[n]));
   const metres=sum.at(-1);if(!(metres>0))continue;
   parts.push({path,sum,start:total,metres,mode:p.mode});total+=metres;
  }
  return total?{from:t.from,to:t.to,parts,total}:null;
 }
 function progress(t,u){
  const travelled=t.total*u;let part=t.parts.findIndex((p,i)=>travelled<p.start+p.metres||i===t.parts.length-1);if(part<0)part=0;
  const p=t.parts[part], local=Math.max(0,Math.min(travelled-p.start,p.metres));let lo=1,hi=p.sum.length-1;
  while(lo<hi){const mid=(lo+hi)>>1;if(p.sum[mid]<local)lo=mid+1;else hi=mid;}
  const fraction=(local-p.sum[lo-1])/(p.sum[lo]-p.sum[lo-1]||1);return {part,vertex:lo,position:interpolate(p.path[lo-1],p.path[lo],fraction)};
 }
 function trace(t,u){
  const {part,vertex,position}=progress(t,u),p=t.parts[part];
  if(part!==partIndex){
   if(partIndex>=0&&ink[partIndex])ink[partIndex].setPath(t.parts[partIndex].path);
   if(!vehicle){label=document.createElement('span');label.className='journey-dot route-vehicle';vehicle=new AMap.Marker({map,position,content:label,anchor:'center',zIndex:170});}
   const name=styles[p.mode].icon;label.dataset.mode=p.mode;label.setAttribute('aria-label',p.mode);label.innerHTML='<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">'+glyph[name]+'</svg>';
   if(!ink[part])ink[part]=new AMap.Polyline({map,path:[p.path[0],p.path[0]],strokeColor:styles[p.mode].color,strokeWeight:6,strokeOpacity:1,strokeStyle:styles[p.mode].dash?'dashed':'solid',lineJoin:'round',zIndex:80});
   partIndex=part;tell('segment',{serial,part});
  }
  vehicle.setPosition(position);ink[part].setPath([...p.path.slice(0,vertex),position]);return position;
 }
 function step(now){frame=0;if(!flight||flight.held)return;const f=flight; f.elapsed+=Math.max(0,now-f.lastTime); f.lastTime=now;
  const raw=Math.min(1,f.elapsed/f.duration),u=raw*raw*(3-2*raw);let c,z;
  if(f.track){
   const centre=trace(f.track,Math.min(1,Math.max(0,(raw-.09)/.80))), edge=raw<.09?raw/.09:raw>.89?(raw-.89)/.11:0;
   if(raw<.09){c=interpolate(f.c0,centre,edge);z=f.z0+(f.cruise-f.z0)*edge;}
   else if(raw>.89){c=interpolate(centre,f.c1,edge);z=f.cruise+(f.z1-f.cruise)*edge;}
   else {c=centre;z=f.cruise;}
  }else{c=interpolate(f.c0,f.c1,u);z=f.z0+(f.z1-f.z0)*u;}
  map.setZoomAndCenter(z,c,true);
  if(raw<1)frame=requestAnimationFrame(step);else{if(vehicle)map.remove(vehicle);vehicle=label=null;flight=null;}
 }
 function hold(){if(flight){cancelAnimationFrame(frame);frame=0;flight.held=true;}}
 function resume(){if(flight?.held){flight.held=false;flight.lastTime=performance.now();frame=requestAnimationFrame(step);}}
 function target(list,selected){if(selected)return [15.5,selected.position];if(!list.length)return null;
  const overlays=list.map(p=>p.marker).concat(lines),pad=[44,42,40,42];if(overlays.length===1)return [14.5,list[0].position];
  const fit=map.getFitZoomAndCenterByOverlays?.(overlays,pad,15);if(Array.isArray(fit)&&Number.isFinite(fit[0])&&fit[1]){const c=coord(fit[1]);if(valid(c))return [fit[0],c];}map.setFitView(overlays,true,pad,15);return null;
 }
 function accept(d){
  if(!Array.isArray(d.pins)||d.pins.length>1000||!Array.isArray(d.tracks)||d.tracks.length>1000||!Number.isSafeInteger(d.serial))return;
  const sig=JSON.stringify([d.pins,d.tracks]),changed=sig!==signature,cut=d.serial!==serial,initial=serial<0;
  if(!cut&&!changed){if(d.reduced&&flight){cancelAnimationFrame(frame);flight.held=false;step(flight.lastTime+flight.duration);}else if(!d.running&&d.stage!=='end')hold();else resume();return;}
  // Derived routes can settle asynchronously; unrelated results must not rewind a shot already in flight.
  if(cut)originOfScene=lastSelected;const previous=originOfScene;
  const incomingNow=!!d.tracks.find(t=>t.from===previous&&t.to===d.selected), incomingBefore=!!tracks.find(t=>t.from===previous&&t.to===d.selected);
  const lateTake=!cut&&!userMoved&&d.running&&d.travel&&incomingNow&&!incomingBefore;
  const preserved=!cut&&!lateTake?flight:null;if(!preserved){clearFlight();clearInk();}
  if(changed){map.remove([...points.values()].map(p=>p.marker).concat(lines));points=new Map();lines=[];
   for(const p of d.pins){if(!valid(p.xy)||typeof p.name!=='string'||!Number.isSafeInteger(p.index)||points.has(p.index))continue;
    const position=displayPosition(...p.xy),el=document.createElement('span');el.className='pin jf-pin';el.textContent=String(p.index+1);const marker=new AMap.Marker({map,position,content:el,title:p.name,anchor:'center'});marker.on('click',()=>tell('pick',{index:p.index}));points.set(p.index,{index:p.index,label:el,marker,position});}
   tracks=d.tracks.map(prepare).filter(Boolean);for(const t of tracks)for(const p of t.parts){lines.push(new AMap.Polyline({map,path:p.path,strokeColor:styles[p.mode].color,strokeWeight:p.mode==='walk'?4:5,strokeOpacity:.80,strokeStyle:styles[p.mode].dash?'dashed':'solid',lineJoin:'round',zIndex:58}));}
   signature=sig;
  }
  for(const p of points.values()){const on=p.index===d.selected;p.label.classList.toggle('is-selected',on);p.marker.setTop(on);}
  serial=d.serial;lastSelected=d.selected;if(cut)userMoved=false;if(preserved||(!cut&&userMoved))return;
  const selected=points.get(d.selected),dest=target([...points.values()],selected);if(!dest)return;
  const track=selected?tracks.find(t=>t.from===previous&&t.to===selected.index):null;
  if((!cut&&!lateTake)||initial||!d.travel||d.reduced||(!d.running&&d.stage!=='end')){map.setZoomAndCenter(dest[0],dest[1],true);return;}
  flight={c0:coord(map.getCenter()),z0:map.getZoom(),c1:dest[1],z1:dest[0],track,cruise:track?Math.max(10,Math.min(16,16-Math.log2(Math.max(1,track.total/1600))*.75)):0,duration:track?(track.parts.length>1?5900:4600):800,elapsed:0,lastTime:performance.now(),held:false};frame=requestAnimationFrame(step);
 }
 return {accept,interrupt(){userMoved=true;clearFlight();clearInk();tell('interrupt');}};
}
addEventListener('message',({source,origin,data:d})=>{
 if(parent===window||source!==parent||!tripParents.includes(origin)||d?.channel!=='pp-map-v1')return;
 if(!parentOrigin && d.kind==='hello')parentOrigin=origin;
 if(parentOrigin!==origin)return;
 if(d.kind==='hello'){if(loadFailed)tell('error');else if(map){tell('ready');if(tilesReady)tell('tiles');}return;}
 if(!map)return;
 if(d.kind==='journey-scene'){film??=journeyLayer();film.accept(d);}
});
for(const name of ['pointerdown','wheel'])canvas.addEventListener(name,()=>film?.interrupt(),{passive:true,capture:true});
canvas.addEventListener('keydown',e=>{if(e.key==='Escape'&&film)tell('escape');else if(['ArrowLeft','ArrowRight','ArrowUp','ArrowDown','+','-'].includes(e.key))film?.interrupt();});
addEventListener('message',({source,origin,data:d})=>{
 if(!map||source!==parent||origin!==parentOrigin||d?.channel!=='pp-map-v1'||d.kind!=='view'||!Array.isArray(d.pins)||d.pins.length>1000)return;
 const sig=JSON.stringify(d.pins);if(sig!==key){key=sig;map.remove(markers.map(m=>m.marker));markers=[];
  for(const p of d.pins){if(!valid(p.xy)||!Number.isSafeInteger(p.index)||typeof p.name!=='string')continue;
   const label=document.createElement('span');label.className='pin';label.textContent=String(p.index+1);const marker=new AMap.Marker({position:displayPosition(...p.xy),content:label,title:p.name,anchor:'center',map});
   marker.on('click',()=>tell('pick',{index:p.index}));markers.push({index:p.index,label,marker});}}
 for(const m of markers){m.label.classList.toggle('is-selected',m.index===d.selected);m.marker.setTop(m.index===d.selected);}
 if(d.serial!==camera){camera=d.serial;if(d.action==='fit'){fit();if(markers.length)touched=true;}if(d.action==='focus'){const m=markers.find(m=>m.index===d.selected);if(m){touched=true;map.setZoomAndCenter(15,m.marker.getPosition());}}}
 if(first&&!touched){if(markers.length){fit();first=false;}else if(valid(d.center)){map.setZoomAndCenter(10,displayPosition(...d.center),true);first=false;}}
});
async function start(){const r=await fetch('/bootstrap',{credentials:'omit',headers:{'X-PlayPair-Map':'renderer'}});if(!r.ok)throw Error('Street map is not configured. Contact the trip organiser or retry later.');const {key,serviceHost}=await r.json();if(serviceHost)window._AMapSecurityConfig={serviceHost};
 await new Promise((ok,no)=>{const s=document.createElement('script');const u=new URL('https://webapi.amap.com/maps');u.searchParams.set('v','2.0');u.searchParams.set('key',key);s.src=u.href;const timer=setTimeout(()=>no(Error('The street map did not load. Check the network and retry.')),15000);s.onload=()=>{clearTimeout(timer);ok()};s.onerror=()=>{clearTimeout(timer);no(Error('Could not reach AMap.'))};document.head.append(s);});
 map=new AMap.Map(canvas,{viewMode:'2D',center:[105,34],zoom:4,dragEnable:true,keyboardEnable:true,touchZoom:true,scrollWheel:false,resizeEnable:true,lang:'en'});
 map.on('click',e=>{if(e.lnglat)tell('inspect',{lng:e.lnglat.getLng(),lat:e.lnglat.getLat()})});
 bindDesktopWheel(canvas,map);output.textContent='Loading map tiles…';map.on('complete',()=>{tilesReady=true;output.textContent='';tell('tiles')});tell('ready');
 setTimeout(()=>{if(output.textContent==='Loading map tiles…')output.textContent='Tiles are taking longer than expected. Check your connection or retry.'},12000);
}start().catch(e=>{loadFailed=true;output.textContent=e.message;tell('error')});
