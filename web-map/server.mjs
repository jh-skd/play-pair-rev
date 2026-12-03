import http from 'node:http';
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';
import { makeRouteReader, routeEndpoint } from './journey-routes.mjs';

// The renderer runs outside the login origin. There is no database, session, admin UI or credential-setting endpoint here.
export const appOrigin = 'https://play-pair.iridoporth.top';
export const mapOrigin = 'https://play-pair-map.iridoporth.top';
const mapHost = new URL(mapOrigin).host;
const amap = 'https://*.amap.com https://*.autonavi.com';
const csp = `default-src 'none'; script-src 'self' 'unsafe-eval' blob: ${amap}; style-src 'self' 'unsafe-inline' ${amap}; font-src 'self' data: ${amap}; img-src 'self' data: blob: ${amap}; connect-src 'self' blob: data: ${amap}; worker-src 'self' blob: ${amap}; frame-src ${amap}; frame-ancestors ${appOrigin}; base-uri 'none'; form-action 'none'`;
const types = { html:'text/html', js:'text/javascript', css:'text/css' };
const assets = new Map(['trip.html','trip.js','style.css','wheel.js','datum.js'].map(name => [
  '/'+name, { type:types[name.split('.').at(-1)], data:readFileSync(new URL('./ui/'+name,import.meta.url)) },
]));
assets.set('/trip-parents.js',{type:types.js,data:`export const tripParents=Object.freeze([${JSON.stringify(appOrigin)}]);`});
const credential = /^[A-Za-z0-9_-]{16,128}$/;
// Only the SDK bootstrap and style endpoints used by this renderer are signed, not arbitrary AMap Web Services.
const signedHosts = new Map([['/v3/log/init','https://restapi.amap.com'],['/v4/map/styles','https://webapi.amap.com']]);
function json(res, status, payload) {
  res.writeHead(status,{'content-type':'application/json; charset=utf-8'}); res.end(JSON.stringify(payload));
}
function limiter(max) {
  let start=0, n=0;
  return () => { const now=Date.now(); if(now-start>=60000){start=now;n=0;} return ++n<=max; };
}
async function limitedBytes(response, limit) {
  const chunks=[];let size=0;
  for await(const chunk of response.body ?? []){ size+=chunk.length;if(size>limit)throw Error('size');chunks.push(chunk); }
  return Buffer.concat(chunks);
}
export function createMapServer({ key='', code='', keyOnly=false, upstream=fetch, readRoute=makeRouteReader(upstream) }={}) {
  if ((key && !credential.test(key)) || (code && (!credential.test(code) || !key || code===key))) throw Error('Invalid web map configuration');
  const configured=!!key && (!!code || keyOnly), signBudget=limiter(240), routeBudget=limiter(120);
  const route=routeEndpoint(readRoute);
  return http.createServer({requestTimeout:20000,headersTimeout:10000,maxHeaderSize:8192},async (req,res)=>{
    res.setHeader('Cache-Control','no-store');res.setHeader('X-Content-Type-Options','nosniff');
    res.setHeader('Content-Security-Policy',csp);res.setHeader('Referrer-Policy','strict-origin-when-cross-origin');
    res.setHeader('Permissions-Policy','geolocation=(), microphone=(), camera=()');
    try {
      if(req.url==='/ready' && req.method==='GET') return json(res,configured?200:503,{status:configured?'configured':'not_configured'});
      if(req.headers.host!==mapHost) return json(res,404,{error:'unknown host'});
      const url=new URL(req.url,mapOrigin);if(url.origin!==mapOrigin)return json(res,400,{error:'invalid URL'});
      if(url.pathname==='/preview-route'){
        if(req.headers.origin!==appOrigin) return json(res,403,{error:'app origin required'});
        res.setHeader('Access-Control-Allow-Origin',appOrigin);res.setHeader('Vary','Origin');
        if(req.method==='OPTIONS'){
          res.writeHead(204,{'Access-Control-Allow-Methods':'POST','Access-Control-Allow-Headers':'Content-Type, X-PlayPair-Route','Access-Control-Max-Age':'600'});return res.end();
        }
        if(req.method!=='POST')return json(res,405,{error:'use POST'});
        if(!routeBudget())return json(res,429,{error:'route limit'});
        return await route(req,res,appOrigin);
      }
      if(req.method!=='GET')return json(res,405,{error:'method'});
      if(req.headers.origin && req.headers.origin!==mapOrigin)return json(res,403,{error:'map origin required'});
      if(url.pathname==='/bootstrap'){
        if(req.headers['x-playpair-map']!=='renderer')return json(res,403,{error:'renderer required'});
        return configured ? json(res,200,code?{key,serviceHost:mapOrigin+'/_AMapService'}:{key}) : json(res,503,{error:'map not configured'});
      }
      if(url.pathname.startsWith('/_AMapService/')){
        const part=url.pathname.slice('/_AMapService'.length).replace(/\/$/,'');
        const host=signedHosts.get(part);if(!host)return json(res,404,{error:'unsupported SDK service'});
        if(!code)return json(res,503,{error:'map signing not configured'});
        if(req.headers['sec-fetch-site']!=='same-origin' && !req.headers.referer?.startsWith(mapOrigin+'/'))return json(res,403,{error:'renderer required'});
        if(!signBudget())return json(res,429,{error:'map limit'});
        const target=new URL(part,host);target.search=url.search;target.searchParams.set('key',key);target.searchParams.set('jscode',code);
        const remote=await upstream(target,{redirect:'error',signal:AbortSignal.timeout(8500),headers:{Accept:'*/*',Referer:mapOrigin+'/'}});
        if(!remote.ok){await remote.body?.cancel();return json(res,502,{error:'map provider unavailable'});}
        const data=await limitedBytes(remote,2*1024*1024);
        if(data.includes(Buffer.from(code)))return json(res,502,{error:'unexpected provider reply'});
        const type=(remote.headers.get('content-type')??'application/octet-stream').split(';')[0].trim().toLowerCase();
        if(!/^(?:application\/(?:json|javascript|x-javascript|octet-stream)|text\/(?:javascript|plain))$/.test(type))return json(res,502,{error:'unexpected provider type'});
        res.writeHead(200,{'content-type':type});return res.end(data);
      }
      const file=assets.get(url.pathname);if(!file)return json(res,404,{error:'not found'});
      res.writeHead(200,{'content-type':file.type+'; charset=utf-8'});res.end(file.data);
    }catch{if(!res.headersSent)json(res,502,{error:'map provider unavailable'});else res.end();}
  });
}
if (process.argv[1] && import.meta.url===pathToFileURL(process.argv[1]).href) {
  const server=createMapServer({key:process.env.AMAP_JS_KEY,code:process.env.AMAP_JS_SECURITY_CODE,keyOnly:process.env.AMAP_JS_ALLOW_KEY_ONLY==='1'});
  server.listen(8080,'0.0.0.0');for(const sig of ['SIGINT','SIGTERM'])process.once(sig,()=>{server.close();server.closeIdleConnections();});
}
