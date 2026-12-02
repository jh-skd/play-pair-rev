// A 2D desktop wheel explicitly drives the camera; don't depend on legacy wheel events inside an iframe.
function bindDesktopWheel(canvas, engine){
 let pending=0,queued=false,x=0,y=0;
 canvas.addEventListener('wheel',event=>{
  if(event.ctrlKey || !Number.isFinite(event.deltaY) || !event.deltaY)return;
  event.preventDefault();
  const bounds=canvas.getBoundingClientRect();x=event.clientX-bounds.left;y=event.clientY-bounds.top;
  const unit=event.deltaMode===1?16:event.deltaMode===2?bounds.height:1;
  pending+=Math.max(-1,Math.min(1,-event.deltaY*unit/240));if(queued)return;queued=true;
  requestAnimationFrame(()=>{queued=false;const delta=pending;pending=0;
   const [min,max]=engine.getZooms(),from=engine.getZoom(),to=Math.max(min,Math.min(max,from+delta));if(Math.abs(to-from)<0.001)return;
   const anchor=engine.containerToLngLat(new AMap.Pixel(x,y)),at=engine.lngLatToPixel(anchor,to);
   const center=engine.pixelToLngLat(new AMap.Pixel(at.x+canvas.clientWidth/2-x,at.y+canvas.clientHeight/2-y),to);
   engine.setZoomAndCenter(to,center,true);
  });
 },{capture:true,passive:false});
}
