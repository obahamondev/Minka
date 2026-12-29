"use strict";
// The artwork is geometry, never workflow state. Accessible HTML controls
// and the linear list below it are backed by the same recorded snapshot.
const stops = ["#26e2bb","#29c7f4","#618bff","#9373ff","#d079ff","#ff7999","#ffb665"];
const ribbons = [...stops, "#4bceb9"].map(s=>s.match(/[0-9a-f]{2}/gi).map(h=>parseInt(h,16)));
const mix = (a,b,f)=>a.map((x,i)=>x*(1-f)+b[i]*f);
const rgb = color=>"rgb("+color.map(x=>Math.min(255,Math.max(0,Math.round(x)))).join(",")+")";
function orbit(i){
  const t=(i-1)*Math.PI/4;
  const vx=320*Math.sin(t),vy=198*Math.cos(2*t);
  const len=Math.hypot(vx,vy);
  const nx=-vy/len,ny=vx/len;
  const x=500-320*Math.cos(t),y=181+99*Math.sin(2*t);
  const width=22+4*Math.cos(t*2-.2)+3*Math.sin(3*t+.6);
  return {x,y,nx,ny,width, point:f=>[x+f*width*nx,y+f*width*ny]};
}
function spectrum(i){
  const k=(i+8)%8,n=Math.floor(k),f=k-n;
  return mix(ribbons[n],ribbons[(n+1)%8],f);
}
function renderLoop(canvas,selected){
  if(!canvas) return;
  const ctx=canvas.getContext("2d");
  if(!ctx) return;
  const dark=document.documentElement.dataset.theme==="dark";
  const scale=2;
  canvas.width=1000*scale;canvas.height=362*scale;
  ctx.scale(scale,scale);
  ctx.lineJoin=ctx.lineCap="round";
  const curve=(a,b,shift=0)=>{
    const p=new Path2D();
    p.moveTo(...orbit(a).point(shift));
    for(let i=a+.009;i<b;i+=.009)p.lineTo(...orbit(i).point(shift));
    p.lineTo(...orbit(b).point(shift));return p;
  };
  // Two crossing spans, with a contact shadow under the upper strand.
  const glow=document.createElement("canvas");
  glow.width=canvas.width;glow.height=canvas.height;
  const g=glow.getContext("2d");g.scale(scale,scale);
  g.lineWidth=55;g.lineJoin=g.lineCap="round";
  for(let i=0;i<8;i++){
    g.strokeStyle=rgb(spectrum(i));g.stroke(curve(i-.52,i+.52));
  }
  ctx.save();
  ctx.setTransform(1,0,0,1,0,0);
  ctx.filter="blur(35px)";
  ctx.globalAlpha=dark?.27:.18;
  ctx.drawImage(glow,0,0);
  ctx.restore();
  // Offset lines show direction and depth even on a low-contrast display.
  for(const offset of [-1.62,1.54]){
    for(let i=0;i<8;i++){
      ctx.strokeStyle=rgb(spectrum(i));
      ctx.globalAlpha=dark?.25:.38;ctx.lineWidth=.8;
      ctx.stroke(curve(i-.45,i+.37,offset));
    }
  }
  ctx.globalAlpha=1;
  function band(a,b){
    for(let i=a;i<b;i+=.007){
      const cur=orbit(i),end=orbit(i+.011);
      const k=(i+8)%8;
      const base=spectrum(i);
      const crease=.5+.24*Math.sin(i*1.59+.3);
      const lit=1-.65*Math.exp(-Math.pow((k-7)/.24,2));
      const active=1+.09*Math.exp(-Math.pow((k-selected)/.4,2));
      const paint=ctx.createLinearGradient(...cur.point(-1),...cur.point(1));
      function tone(u,shade,white){
        const c=mix(base.map(x=>x*shade),[235,252,255],white);
        paint.addColorStop(u,rgb(c.map(x=>x*lit*active)));
      }
      tone(0,.64,.20);tone(.02,1,.46);tone(.047,.98,.12);
      tone(crease*.74,.97,.06);tone(crease-.019,1,.32);
      tone(crease,.70,.06);tone(crease+.025,.57,.00);
      tone(.8,.48,.00);tone(.94,.71,.06);tone(.98,1,.27);tone(1,.58,.05);
      ctx.fillStyle=paint;
      ctx.beginPath();
      ctx.moveTo(...cur.point(-1));ctx.lineTo(...end.point(-1));
      ctx.lineTo(...end.point(1));ctx.lineTo(...cur.point(1));
      ctx.fill();
    }
    for(const [off,alpha] of [[-.8,.32],[-.69,.18],[.58,.18],[.7,.29],[.86,.34]]){
      ctx.strokeStyle="rgba(230,255,255,"+alpha+")";
      ctx.lineWidth=.8;ctx.stroke(curve(a,b,off));
    }
  }
  band(5,9.99);
  band(1.96,5.01);
  // The last arrow on each side of the underpass is also readable without hue.
  for(const i of [.54,1.51,2.46,3.54,4.49,5.46,6.43,7.57]){
    const p=orbit(i);
    ctx.save();ctx.translate(p.x,p.y);ctx.rotate(Math.atan2(-p.nx,p.ny));
    ctx.strokeStyle="rgba(255,255,255,.89)";ctx.lineWidth=2.6;
    ctx.beginPath();ctx.moveTo(-4,-6);ctx.lineTo(2,0);ctx.lineTo(-4,6);ctx.stroke();ctx.restore();
  }
}
