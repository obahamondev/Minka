<script setup lang="ts">
import {onMounted,onBeforeUnmount,watch,ref} from 'vue'
import type {TicketRow} from '../types'
const props=defineProps<{stages:string[]; labels:string[];tickets:TicketRow[];selected:string;enabled:boolean}>()
const emit=defineEmits<{choose:[stage:string]}>()
const host=ref<HTMLDivElement|null>(null),webgl=ref(false)
const colors=['#0ea5e9','#38bdf8','#14b8a6','#10b981','#8b5cf6','#d946ef','#f59e0b']
let cleanup=()=>{},transform=(_:string)=>{},cancelled=false
const count=(stage:string)=>props.tickets.filter(t=>t.phase===stage).length
onMounted(async()=>{
  if(!props.enabled||!host.value||matchMedia('(prefers-reduced-motion: reduce)').matches)return
  try{
    const THREE=await import('three');if(cancelled||!host.value)return
    const el=host.value, scene=new THREE.Scene(),camera=new THREE.PerspectiveCamera(38,1,.1,100),renderer=new THREE.WebGLRenderer({antialias:true,alpha:true,powerPreference:'low-power'})
    renderer.setPixelRatio(Math.min(devicePixelRatio,2));renderer.setClearColor(0,0);el.appendChild(renderer.domElement);renderer.domElement.setAttribute('aria-hidden','true')
    const group=new THREE.Group();scene.add(group);group.rotation.x=-.35;group.rotation.z=-.02;camera.position.set(0,0,13)
    scene.add(new THREE.AmbientLight(0xffffff,2.1));const light=new THREE.DirectionalLight(0xffffff,3);light.position.set(-4,5,5);scene.add(light)
    const mats:any[]=[];const meshes:any[]=[]
    function p(t:number){return new THREE.Vector3(3.5*Math.sin(t),1.75*Math.sin(t)*Math.cos(t),.3*Math.cos(t))}
    for(let i=0;i<7;i++){
      const points=[];for(let n=0;n<=40;n++)points.push(p((i+n/40)*Math.PI*2/7));
      const c=new THREE.CatmullRomCurve3(points);const m=new THREE.MeshStandardMaterial({color:colors[i],metalness:.35,roughness:.3,emissive:colors[i],emissiveIntensity:.08});mats.push(m)
      const tube=new THREE.Mesh(new THREE.TubeGeometry(c,44,.12,10,false),m);tube.userData.stage=props.stages[i];group.add(tube);meshes.push(tube)
    }
    let raf=0; const render=()=>{renderer.render(scene,camera)}
    transform=(stage)=>{mats.forEach((m,i)=>{m.emissiveIntensity=props.stages[i]===stage? .65:.08});render()}
    const size=()=>{if(!el.clientWidth||!el.clientHeight)return;camera.aspect=el.clientWidth/el.clientHeight;camera.updateProjectionMatrix();renderer.setSize(el.clientWidth,el.clientHeight);render()}
    const observer=new ResizeObserver(size);observer.observe(el);size();webgl.value=true
    const ray=new THREE.Raycaster(),pointer=new THREE.Vector2();const pick=(e:PointerEvent)=>{const r=renderer.domElement.getBoundingClientRect();pointer.set((e.clientX-r.left)/r.width*2-1,-(e.clientY-r.top)/r.height*2+1);ray.setFromCamera(pointer,camera);return ray.intersectObjects(meshes)[0]?.object.userData.stage as string|undefined}
    const click=(e:PointerEvent)=>{const stage=pick(e);if(stage)emit('choose',stage)};renderer.domElement.addEventListener('pointerup',click)
    const move=(e:PointerEvent)=>{const stage=pick(e);if(stage)transform(stage);else transform(props.selected)};renderer.domElement.addEventListener('pointermove',move)
    cleanup=()=>{cancelAnimationFrame(raf);observer.disconnect();renderer.domElement.removeEventListener('pointerup',click);renderer.domElement.removeEventListener('pointermove',move);group.traverse((o:any)=>o.geometry?.dispose());mats.forEach(m=>m.dispose());renderer.dispose();renderer.domElement.remove()};transform(props.selected)
  }catch{webgl.value=false}
})
watch(()=>props.selected,stage=>transform(stage));onBeforeUnmount(()=>{cancelled=true;cleanup()})
</script>
<template><div class="infinity"><div ref="host" class="graph-canvas" v-show="webgl"></div><svg v-if="!webgl" class="graph-svg" viewBox="0 0 720 260" aria-hidden="true"><defs><linearGradient id="loop" x1="0" x2="1"><stop stop-color="#0ea5e9"/><stop offset=".35" stop-color="#14b8a6"/><stop offset=".7" stop-color="#8b5cf6"/><stop offset="1" stop-color="#f59e0b"/></linearGradient></defs><path d="M 360 130 C 230 -55 23 0 23 130 C 23 260 230 315 360 130 C 490 -55 697 0 697 130 C 697 260 490 315 360 130" fill="none" stroke="url(#loop)" stroke-width="28" stroke-linecap="round" opacity=".12"/><path d="M 360 130 C 230 -55 23 0 23 130 C 23 260 230 315 360 130 C 490 -55 697 0 697 130 C 697 260 490 315 360 130" fill="none" stroke="url(#loop)" stroke-width="10" stroke-linecap="round"/></svg><div class="phase-selector" aria-label="Workflow stages"><button v-for="(stage,i) in stages" :key="stage" :class="['phase-select',`phase-${i}`,{active:stage===selected}]" :aria-pressed="stage===selected" @click="emit('choose',stage)"><span class="phase-dot"></span><span>{{labels[i]||stage}}</span><strong>{{count(stage)}}</strong></button></div></div></template>
