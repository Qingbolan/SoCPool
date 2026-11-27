import * as T from "three";
import { cameraForDesk, lighting } from "./camera.mjs";
import { gesture, makeEffects } from "./reactions.mjs";
import { Duck } from "./duck.mjs";
import { computerOnDesk } from "./study.mjs";
import {
  place,
  group,
  oval,
  block,
  tube,
  flat,
  glow,
  wave,
  release,
} from "./shapes.mjs";

const smooth = T.MathUtils.smoothstep;
const pulse = (t, a, b, c, d) => smooth(t, a, b) - smooth(t, c, d);
const track = new T.CatmullRomCurve3(
  [
    [0, 1.08, 2.28],
    [0.601, 1.29, 2.36],
    [1.06, 1.99, 2.283],
    [1.32, 2.61, 2.116],
    [0.82, 3.28, 1.702],
    [0, 3.754, 1.23],
    [-1.066, 3.449, 1.328],
    [-1.344, 2.619, 1.584],
    [-1.176, 1.707, 1.953],
    [-0.56, 1.476, 2.51],
    [0.392, 1.475, 2.53],
    [0.932, 1.656, 2.32],
    [0.78, 1.311, 2.37],
    [0, 1.09, 2.295],
  ].map((v) => new T.Vector3(...v)),
);

function firefly(scene) {
  const bug = group(scene);
  const mint = flat(0x89ffbf);
  oval(bug, mint, 0, 0, 0, 0.143, 0.164, 0.134);
  for (const s of [-1, 1]) {
    oval(bug, 0x1e2443, s * 0.055, 0.034, 0.12, 0.018, 0.029, 0.019);
    tube(
      bug,
      mint,
      [
        [s * 0.04, 0.129, 0],
        [s * 0.069, 0.215, 0],
        [s * 0.112, 0.23, 0],
      ],
      0.009,
    );
    oval(bug, mint, s * 0.112, 0.23, 0, 0.023, 0.023, 0.023);
  }
  const wings = [-1, 1].map((s) =>
    oval(
      bug,
      flat(0xddfffc, { transparent: true, opacity: 0.9 }),
      s * 0.168,
      0.09,
      -0.012,
      0.123,
      0.059,
      0.055,
    ),
  );
  glow(bug, 0x5bfcb6, 0, 0, 0, 1.15, 0.412);
  const light = place(bug, new T.PointLight(0x68ffe5, 1, 3), 0, 0, 0.05);
  const trail = Array.from({ length: 14 }, (_, i) =>
    oval(scene, i % 2 ? mint : flat(0xffecb2), 0, 0, 0, 1, 1, 1),
  );
  return (t, visible) => {
    const u = smooth(t, 0.1, 0.783);
    const size = visible * pulse(t, 0.114, 0.204, 0.676, 0.767);
    bug.position.copy(track.getPoint(u));
    bug.position.y += 0.067 * wave(9, t);
    bug.rotation.z = 0.19 * wave(6, t);
    bug.scale.setScalar(size);
    light.intensity = size * 0.321;
    wings.forEach(
      (w, i) => (w.rotation.z = (i ? 1 : -1) * (0.42 + 0.627 * wave(91, t))),
    );
    trail.forEach((dot, i) => {
      const f = (i + 1) / trail.length;
      dot.position.copy(track.getPoint(Math.max(0, u - 0.147 * f)));
      dot.position.y += 0.111 * wave(7, t, i * 2);
      dot.scale.setScalar(size * (1 - f) * 0.027);
    });
    return bug.position;
  };
}

function heart(scene) {
  const pixels = group(scene, 0, 1.288, 2.395);
  const rows = [
    "0110110",
    "1111111",
    "1111111",
    "0111110",
    "0011100",
    "0001000",
  ];
  rows.forEach((r, y) =>
    [...r].forEach((cell, x) => {
      if (cell === "1")
        block(
          pixels,
          flat(0xff748a),
          (x - 3) * 0.074,
          (2.5 - y) * 0.074,
          0,
          0.073,
          0.073,
          0.065,
          0.01,
        );
    }),
  );
  glow(pixels, 0xff436a, 0, 0, 0, 1.276, 0.365);
  return (t, visible) => {
    const rise = smooth(t, 0.747, 0.95);
    pixels.position.y = 1.22 + rise * 0.48;
    pixels.scale.setScalar(
      visible * pulse(t, 0.746, 0.79, 0.88, 0.95) * (1 + 0.102 * wave(13, t)),
    );
    pixels.rotation.z = 0.115 * wave(3, t);
  };
}

export async function createStory(canvas, backdrop, width) {
  const plate = await new T.TextureLoader().loadAsync(backdrop);
  plate.colorSpace = T.SRGBColorSpace;
  const renderer = new T.WebGLRenderer({
    canvas,
    antialias: true,
    powerPreference: "low-power",
  });
  renderer.setSize(width, (width * 5) / 8, false);
  const camera = cameraForDesk(),
    scene = new T.Scene();
  scene.background = plate;
  lighting(scene);
  const laptop = computerOnDesk(scene);
  const ducks = [
    new Duck(scene, "headphones", -2.046, 0.69, 0.104, 0.733, 0.38, 0.216),
    new Duck(scene, "scholar", 0.006, 0, -0.226, 1.034, 0, 0.31),
    new Duck(scene, "sprout", 1.957, 0, 0.648, 0.824, -0.462, 0.43),
  ];
  // Gaze anchors use the actual projected eyes for each seat, in film coordinates.
  const anchors = ducks.map((d) => {
    const p = new T.Vector3(0, 1.796, 0.781).applyQuaternion(
      new T.Quaternion().setFromAxisAngle(new T.Vector3(0, 1, 0), d.yaw),
    );
    return p
      .multiplyScalar(d.root.scale.x)
      .add(d.root.position)
      .project(camera);
  });
  const follow = firefly(scene),
    cheer = heart(scene);
  const target = new T.Vector3();
  const effects = makeEffects(scene, laptop);
  const ray = new T.Raycaster();
  const pickable = [laptop.root, ...ducks.map((duck) => duck.root)];
  const owners = new Map(ducks.map((duck) => [duck.root, duck.kind]));
  return {
    pick(x, y) {
      ray.setFromCamera(new T.Vector2(x, y), camera);
      // Include the laptop as an occluder, but omit transparent shadows/glows.
      const hit = ray
        .intersectObjects(pickable, true)
        .find(({ object }) => object.isMesh && !object.material.transparent);
      if (!hit) return null;
      let root = hit.object;
      while (root.parent !== scene) root = root.parent;
      return owners.get(root) ?? null;
    },
    draw(phase, pointer, turn, dt, reaction) {
      const t = (phase + 0.332) % 1;
      const activity = reaction ? pulse(reaction.t, 0, 0.1, 0.89, 1) : 0;
      const idle = (1 - turn) * (1 - activity);
      const bug = follow(t, idle);
      const attention = idle * pulse(t, 0.12, 0.242, 0.716, 0.79);
      const celebrating = idle * pulse(t, 0.719, 0.794, 0.898, 0.965);
      target.copy(bug).project(camera);
      ducks.forEach((duck, i) => {
        const anchor = anchors[i];
        const blend = pointer?.weight ?? 0;
        const x = T.MathUtils.lerp(target.x, pointer?.x ?? 0, blend);
        const y = T.MathUtils.lerp(target.y, pointer?.y ?? 0, blend);
        const dx = (x - anchor.x) * 1.6,
          dy = y - anchor.y;
        const len = Math.hypot(dx, dy, 0.324);
        const gaze = blend + (1 - blend) * attention * 0.649;
        const look = {
          x: (dx / len) * gaze,
          y: (dy / len) * gaze - 0.182 * (1 - gaze),
        };
        const hop = Math.max(0, 1 - ((t - 0.823 - i * 0.019) / 0.049) ** 2);
        const reach = pulse(t, 0.574, 0.648, 0.693, 0.758);
        duck.pose(
          t,
          look,
          turn,
          hop * idle,
          celebrating + (i === 2 ? reach * idle : 0),
          dt,
          gesture(duck.kind, i, reaction),
        );
      });
      cheer(t, idle);
      effects(reaction);
      laptop.icon.color.setHex(celebrating > 0.3 ? 0xffef91 : 0x88ffe3);
      renderer.render(scene, camera);
    },
    resize(width) {
      if (canvas.width !== width)
        renderer.setSize(width, Math.round((width * 5) / 8), false);
    },
    dispose() {
      release(scene);
      renderer.dispose();
    },
  };
}
