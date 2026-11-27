import * as T from "three";
import { RoundedBoxGeometry } from "three/addons/geometries/RoundedBoxGeometry.js";

export const pi = Math.PI;
export const wave = (cycles, t, phase = 0) =>
  Math.sin(2 * pi * cycles * t + phase);
export function randomSource(seed) {
  return () => (seed = (1664525 * seed + 1013904223) >>> 0) / 4294967296;
}
export function place(parent, item, x = 0, y = 0, z = 0) {
  item.position.set(x, y, z);
  parent.add(item);
  return item;
}
export const group = (parent, ...xyz) => place(parent, new T.Group(), ...xyz);
export const lit = (color, options = {}) =>
  new T.MeshStandardMaterial({ color, roughness: 0.57, ...options });
export const flat = (color, options = {}) =>
  new T.MeshBasicMaterial({ color, ...options });
export function mesh(parent, geometry, material, ...xyz) {
  const object = new T.Mesh(
    geometry,
    material.isMaterial ? material : lit(material),
  );
  object.castShadow = object.receiveShadow =
    !object.material.isMeshBasicMaterial;
  return place(parent, object, ...xyz);
}
const sphere = new T.SphereGeometry(1, 32, 22);
const smallSphere = new T.SphereGeometry(1, 14, 10);
export function oval(p, c, x, y, z, w, h, d) {
  const m = mesh(
    p,
    Math.max(w, h, d) < 0.074 ? smallSphere : sphere,
    c,
    x,
    y,
    z,
  );
  m.scale.set(w, h, d);
  return m;
}
export function block(p, c, x, y, z, w, h, d, r = 0) {
  return mesh(
    p,
    r ? new RoundedBoxGeometry(w, h, d, 3, r) : new T.BoxGeometry(w, h, d),
    c,
    x,
    y,
    z,
  );
}
export function ring(p, c, x, y, z, r, thick) {
  return mesh(p, new T.TorusGeometry(r, thick, 16, 64), c, x, y, z);
}
export function tube(p, c, points, r) {
  const path = new T.CatmullRomCurve3(points.map((v) => new T.Vector3(...v)));
  return mesh(p, new T.TubeGeometry(path, 40, r, 10, false), c);
}
export function texture(width, height, draw) {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  draw(canvas.getContext("2d"), width, height);
  const map = new T.CanvasTexture(canvas);
  map.colorSpace = T.SRGBColorSpace;
  map.anisotropy = 4;
  return map;
}
export function label(p, text, color, x, y, z, w, h) {
  const map = texture(1024, 192, (ctx, W, H) => {
    ctx.fillStyle = new T.Color(color).getStyle();
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.font = "bold 148px Arial";
    ctx.scale(Math.min(3.4, (W * 0.95) / ctx.measureText(text).width), 1);
    ctx.translate((W / 2) * (1 / ctx.getTransform().a - 1), 0);
    ctx.fillText(text, W / 2, H * 0.54, W * 0.96);
  });
  return mesh(
    p,
    new T.PlaneGeometry(w, h),
    flat(0xffffff, { map, transparent: true, depthWrite: false }),
    x,
    y,
    z,
  );
}
const feather = texture(256, 256, (ctx) => {
  const g = ctx.createRadialGradient(128, 128, 0, 128, 128, 128);
  for (const [k, a] of [
    [0, 1],
    [0.16, 0.85],
    [0.35, 0.48],
    [0.62, 0.16],
    [1, 0],
  ])
    g.addColorStop(k, "rgba(255,255,255," + a + ")");
  ctx.fillStyle = g;
  ctx.fillRect(0, 0, 256, 256);
});
export function glow(p, c, x, y, z, size, intensity) {
  const sprite = place(
    p,
    new T.Sprite(
      new T.SpriteMaterial({
        map: feather,
        color: c,
        transparent: true,
        depthWrite: false,
        opacity: intensity,
        blending: T.AdditiveBlending,
      }),
    ),
    x,
    y,
    z,
  );
  sprite.scale.setScalar(size);
  return sprite;
}
export function contact(p, x, y, z, w, d, opacity = 0.85) {
  const ao = mesh(
    p,
    new T.PlaneGeometry(w, d),
    flat(0x130921, {
      map: feather,
      transparent: true,
      depthWrite: false,
      opacity,
    }),
    x,
    y + 0.004,
    z,
  );
  ao.rotation.x = -pi / 2;
  return ao;
}

export function release(scene) {
  const resources = new Set();
  scene.traverse((obj) => {
    if (obj.geometry) resources.add(obj.geometry);
    if (obj.material) {
      resources.add(obj.material);
      if (obj.material.map) resources.add(obj.material.map);
    }
    if (obj.shadow) resources.add(obj.shadow);
  });
  if (scene.background?.isTexture) resources.add(scene.background);
  for (const resource of resources) resource.dispose();
}
