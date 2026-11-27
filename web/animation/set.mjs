// Render the immobile set once at production quality. The live camera uses
// the same frustum, so the actors' feet still meet the book and the desktop.
import * as T from "three";
import { campus, desk } from "./study.mjs";
import { release, texture } from "./shapes.mjs";
import { lighting, cameraForDesk } from "./camera.mjs";

export function renderSet(width) {
  const h = (width * 5) / 8;
  const renderer = new T.WebGLRenderer({
    antialias: true,
    preserveDrawingBuffer: true,
  });
  renderer.setSize(width, h);
  const camera = cameraForDesk();
  const distance = new T.Scene();
  distance.background = new T.Color(0x151e45);
  distance.add(new T.AmbientLight(0xa9acfa, 1.1));
  campus(distance);
  renderer.render(distance, camera);
  const scene = new T.Scene();
  scene.background = texture(width, h, (ctx) => {
    ctx.filter = "blur(" + width * 0.00154 + "px)";
    ctx.drawImage(renderer.domElement, -6, -6, width + 12, h + 12);
  });
  release(distance);
  const sun = lighting(scene);
  renderer.shadowMap.enabled = true;
  renderer.shadowMap.type = T.VSMShadowMap;
  sun.castShadow = true;
  Object.assign(sun.shadow.camera, {
    left: -5,
    right: 5,
    top: 5,
    bottom: -5,
    near: 0.3,
    far: 19,
  });
  sun.shadow.mapSize.set(1536, 1536);
  sun.shadow.radius = 8;
  sun.shadow.blurSamples = 12;
  sun.shadow.normalBias = 0.018;
  desk(scene);
  renderer.render(scene, camera);
  const plate = renderer.domElement.toDataURL("image/webp", 0.95);
  release(scene);
  renderer.dispose();
  return plate;
}
