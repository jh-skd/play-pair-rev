import test from 'node:test';
import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { request } from 'node:http';
import { once } from 'node:events';
import { appOrigin, mapOrigin, createMapServer } from '../server.mjs';

const host = new URL(mapOrigin).host;
const key = randomBytes(16).toString('hex'), code=randomBytes(16).toString('hex');
async function fixture(t, options={}) {
  const s=createMapServer(options); s.listen(0,'127.0.0.1');await once(s,'listening');
  t.after(()=>new Promise(r=>s.close(r)));
  return (path,{headers={},method='GET',body}={})=>new Promise((resolve,reject)=>{
    const q=request({method,hostname:'127.0.0.1',port:s.address().port,path,headers:{Host:host,...headers}},r=>{
      const b=[];r.on('data',c=>b.push(c));r.on('end',()=>resolve({status:r.statusCode,headers:r.headers,text:Buffer.concat(b).toString()}));
    });q.on('error',reject);q.end(body);
  });
}
const renderer={'X-PlayPair-Map':'renderer'};
test('only an isolated HTTPS map can bootstrap, no setup UI or public API, missing code fails closed by default',async t=>{
  const get=await fixture(t,{key}); assert.equal((await get('/ready')).status,503);
  assert.equal((await get('/bootstrap',{headers:renderer})).status,503);
  assert.equal((await get('/trip.html',{headers:{Host:'wrong.example'}})).status,404);
  const map=await get('/trip.html');assert.equal(map.status,200);assert.ok(map.headers['content-security-policy'].includes('frame-ancestors '+appOrigin+';'));
  for(const path of ['/session','/setup.html','/api/trips','/map-status'])assert.equal((await get(path)).status,404);
  const legacy=await fixture(t,{key,keyOnly:true});assert.deepEqual(JSON.parse((await legacy('/bootstrap',{headers:renderer})).text),{key});
  assert.equal((await legacy('/bootstrap',{headers:{...renderer,Origin:'https://other.example'}})).status,403);
  assert.equal((await legacy('/bootstrap',{headers:renderer})).headers['access-control-allow-origin'],undefined);
});
test('only map init/style services can be signed; credentials never enter replies or forwarded user headers',async t=>{
  const calls=[]; const get=await fixture(t,{key,code,upstream:async(u,o)=>{calls.push([u,o]);return new Response(calls.length===1?'{}':code,{headers:{'content-type':'application/json'}});}});
  assert.deepEqual(JSON.parse((await get('/bootstrap',{headers:renderer})).text),{key,serviceHost:mapOrigin+'/_AMapService'});
  assert.equal((await get('/_AMapService/v3/log/init')).status,403);
  const headers={Referer:mapOrigin+'/trip.html',Cookie:'fixture=only',Authorization:'not-forwarded'};
  assert.equal((await get('/_AMapService/v3/place/text',{headers})).status,404);
  const r=await get('/_AMapService/v3/log/init',{headers});assert.equal(r.status,200);
  assert.equal(calls[0][0].origin,'https://restapi.amap.com');assert.equal(calls[0][0].searchParams.get('jscode'),code);
  assert.equal(calls[0][1].headers.Cookie,undefined);assert.equal(calls[0][1].headers.Authorization,undefined);
  const echoed=await get('/_AMapService/v4/map/styles',{headers});assert.equal(echoed.status,502);assert.ok(!echoed.text.includes(code));assert.equal(calls[1][0].origin,'https://webapi.amap.com');
});
test('the trusted app can request a sample route over CORS without cookies or an upstream call',async t=>{
  const get=await fixture(t,{key,keyOnly:true,upstream:()=>{throw Error('no outside network');}});
  const headers={Origin:appOrigin,'X-PlayPair-Route':'preview','Content-Type':'application/json'}, method='POST';
  const body=JSON.stringify({mode:'metro',from:[113.31917,23.10847],to:[113.32175,23.1179]});
  const pre=await get('/preview-route',{method:'OPTIONS',headers});assert.equal(pre.status,204);assert.equal(pre.headers['access-control-allow-origin'],appOrigin);assert.equal(pre.headers['access-control-allow-credentials'],undefined);
  const r=await get('/preview-route',{method,headers,body});assert.equal(r.status,200);assert.deepEqual(JSON.parse(r.text).parts.map(p=>p.mode),['walk','metro','walk']);
  assert.equal((await get('/preview-route',{method,headers:{...headers,Origin:'https://other.example'},body})).status,403);
});
