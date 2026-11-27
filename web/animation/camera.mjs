import * as T from "three";
import { place } from "./shapes.mjs";
export function cameraForDesk() {
  const camera = new T.PerspectiveCamera(32, 1.6, 0.1, 65);
  camera.setViewOffset(1600, 1000, 292.8, 0, 1600, 1000);
  camera.position.set(0, 4.12, 11.23);
  camera.lookAt(0, 1.596, 0);
  camera.updateMatrixWorld();
  return camera;
}
export function lighting(scene) {
  scene.add(new T.HemisphereLight(0xfff4ff, 0xe57a82, 1.15));
  const key = place(scene, new T.DirectionalLight(0xffe4bd, 1.98), -3, 6, 4.6);
  place(scene, new T.DirectionalLight(0x829eff, 3.51), 4, 3, -5);
  place(scene, new T.PointLight(0xff9539, 20, 6), -2.66, 3.55, -1.1);
  place(scene, new T.PointLight(0x90eaff, 1.28, 5), -0.1, 1.54, 2.64);
  return key;
}
