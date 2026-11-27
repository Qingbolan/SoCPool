import * as T from "three";
import {
  group,
  lit,
  flat,
  oval,
  block,
  ring,
  tube,
  contact,
  wave,
  pi,
  mesh,
} from "./shapes.mjs";

const plumage = lit(0xffcd2d, { roughness: 0.68, emissive: 0x401407 });
const wingColor = lit(0xffb92e, { roughness: 0.56 });
const orange = lit(0xff7027, { roughness: 0.42 });
const brass = lit(0xfcb959, { metalness: 0.2, roughness: 0.31 });
const indigo = lit(0x242953);
const trim = lit(0x1d1a35);
const ink = lit(0x201421, { roughness: 0.265 });

const glint = flat(0xfffdf5);
const mix = T.MathUtils.lerp;

// Color the surface itself. The cheeks and bib stay flush at every angle.
function down(head, hat = false) {
  const geo = new T.SphereGeometry(1, 96, 64);
  const xyz = geo.attributes.position;
  const colors = [];
  const tint = new T.Color(),
    peach = new T.Color(0xff7540),
    cream = new T.Color(0xffed95);
  for (let i = 0; i < xyz.count; i++) {
    const x = xyz.getX(i),
      y = xyz.getY(i),
      z = xyz.getZ(i);
    tint.setHex(0xffd337);
    if (head) {
      const blush =
        ((Math.abs(x) - 0.632) / 0.174) ** 2 + ((y + 0.197) / 0.109) ** 2;
      tint.lerp(
        peach,
        (z > 0 ? 0.9 : 0) * (1 - T.MathUtils.smoothstep(blush, 0.15, 0.79)),
      );
      tint.multiplyScalar(
        0.795 + 0.205 * T.MathUtils.smoothstep(y, -0.51, 0.175),
      );
      if (hat)
        tint.multiplyScalar(
          1 -
            0.39 *
              T.MathUtils.smoothstep(y + x * 0.088 - z * 0.116, 0.375, 0.773),
        );
    } else {
      const bib = x * x + 0.88 * (y + 0.119) ** 2;
      tint.lerp(
        cream,
        z > 0 ? 1 - T.MathUtils.smoothstep(bib, 0.505, 0.62) : 0,
      );
      tint.multiplyScalar(1 - 0.51 * T.MathUtils.smoothstep(y, 0.19, 0.656));
    }
    colors.push(tint.r, tint.g, tint.b);
  }
  geo.setAttribute("color", new T.Float32BufferAttribute(colors, 3));
  return geo;
}
const face = down(true),
  capped = down(true, true),
  body = down(false);
const downMaterial = lit(0xffffff, {
  vertexColors: true,
  roughness: 0.78,
  emissive: 0x2b1000,
});

// A fine, view-dependent downy edge catches the two study lights.
downMaterial.onBeforeCompile = (shader) => {
  shader.fragmentShader = shader.fragmentShader.replace(
    "#include <opaque_fragment>",
    `
   float edge = pow(1.0 - clamp(dot(normal,normalize(vViewPosition)),0.0,1.0),2.6);
   vec3 rim = mix(vec3(.95,.43,.095),vec3(.46,.57,.98),smoothstep(-.55,.81,normal.x));
   outgoingLight += rim * edge * smoothstep(-.8,.49,normal.y) * .72;
   #include <opaque_fragment>
 `,
  );
};

function scholar(p) {
  const cap = group(p);
  cap.rotation.set(0.109, 0.086, 0.099);
  cap.translateY(0.693);
  mesh(
    cap,
    new T.CylinderGeometry(0.544, 0.621, 0.244, 48),
    indigo,
    0,
    0.034,
    0,
  );
  ring(cap, brass, 0, -0.091, 0, 0.619, 0.017).rotation.x = pi / 2;
  block(cap, trim, 0, 0.197, 0, 1.477, 0.095, 1.477, 0.047);
  block(cap, indigo, 0, 0.242, 0, 1.453, 0.032, 1.453, 0.016);
  oval(cap, brass, 0, 0.273, 0, 0.075, 0.034, 0.075);
  tube(
    cap,
    brass,
    [
      [0, 0.279, 0],
      [-0.503, 0.278, 0.361],
      [-0.74, 0.267, 0.589],
      [-0.788, 0.199, 0.604],
    ],
    0.018,
  );
  const tassel = group(cap, -0.788, 0.199, 0.604);
  tube(
    tassel,
    brass,
    [
      [0, 0, 0],
      [-0.009, -0.099, 0.012],
      [-0.016, -0.237, 0.027],
    ],
    0.015,
  );
  oval(tassel, brass, -0.016, -0.234, 0.027, 0.054, 0.052, 0.054);
  for (let i = -2; i <= 2; i++) {
    tube(
      tassel,
      i % 2 ? brass : 0xff992d,
      [
        [-0.016, -0.236, 0.027],
        [-0.016 + i * 0.016, -0.313, 0.031],
        [-0.016 + i * 0.03, -0.464, 0.044],
      ],
      0.017,
    );
  }
  for (const s of [-1, 1]) {
    const frame = group(p, s * 0.394, 0.113, 0.834);
    frame.rotation.y = s * 0.376;
    ring(frame, trim, 0, 0, 0, 0.259, 0.029);
    ring(frame, brass, 0, 0, 0.017, 0.239, 0.004);
    oval(p, brass, s * 0.916, 0.018, -0.024, 0.025, 0.039, 0.039);
    oval(frame, brass, s * 0.265, 0.028, 0, 0.041, 0.038, 0.035);
    tube(
      p,
      trim,
      [
        [s * 0.635, 0.138, 0.739],
        [s * 0.788, 0.114, 0.517],
        [s * 0.886, 0.069, 0.211],
        [s * 0.912, 0.012, -0.04],
      ],
      0.024,
    );
  }
  tube(
    p,
    trim,
    [
      [-0.157, 0.096, 0.931],
      [0, 0.147, 0.962],
      [0.157, 0.096, 0.931],
    ],
    0.024,
  );
  return (t, away) =>
    (tassel.rotation.z =
      -0.066 + 0.09 * wave(5, t) - 0.17 * Math.sin(away * pi));
}

function headphones(p) {
  const caseColor = lit(0xff6231, { roughness: 0.38 });
  const arc = Array.from({ length: 17 }, (_, i) => [
    0.946 * Math.cos((pi * i) / 16),
    0.884 * Math.sin((pi * i) / 16),
    -0.048,
  ]);
  tube(p, trim, arc, 0.093);
  tube(
    p,
    caseColor,
    arc.map(([x, y, z]) => [x * 1.064, y * 1.064, z + 0.047]),
    0.042,
  );
  for (const s of [-1, 1]) {
    const ear = group(p, s * 0.904, 0.02, -0.024);
    ear.rotation.y = (s * pi) / 2;
    oval(ear, trim, 0, 0, 0, 0.367, 0.402, 0.158);
    oval(ear, caseColor, 0, 0, 0.122, 0.326, 0.342, 0.143);
    oval(ear, indigo, 0, 0, 0.238, 0.222, 0.229, 0.041);
    ring(ear, brass, 0, 0, 0.253, 0.205, 0.012);
    for (let j = -1; j <= 1; j++)
      block(
        ear,
        glint,
        0.059 * j,
        0,
        0.278,
        0.028,
        j ? 0.099 : 0.176,
        0.016,
        0.008,
      );
  }
}
function sprout(p) {
  const stem = group(p, 0, 0.768, 0);
  tube(
    stem,
    0x1d864c,
    [
      [0, 0, 0],
      [0, 0.181, 0],
      [0.049, 0.32, 0],
    ],
    0.031,
  );
  for (const s of [-1, 1]) {
    const leaf = group(stem, s * 0.157, s === 1 ? 0.341 : 0.286, 0);
    leaf.rotation.z = s * 0.516;
    oval(leaf, s === 1 ? 0x77e682 : 0x39c999, 0, 0, 0, 0.227, 0.105, 0.108);
    tube(
      leaf,
      0xbbed7e,
      [
        [-0.14, -0.015, 0.085],
        [0, 0, 0.108],
        [0.14, 0.023, 0.082],
      ],
      0.009,
    );
  }
  return (t) => (stem.rotation.z = 0.119 * wave(6, t));
}
function backpack(p) {
  const pack = group(p, 0, 0.666, -0.58);
  const canvas = lit(0xfb6235, { roughness: 0.71 });
  block(pack, canvas, 0, 0, -0.081, 1.074, 0.866, 0.465, 0.203);
  block(pack, 0xfc8543, 0, -0.117, -0.324, 0.79, 0.395, 0.144, 0.072);
  block(pack, 0x9b392c, 0, -0.032, -0.401, 0.681, 0.028, 0.012, 0.006);
  block(pack, brass, 0.209, -0.076, -0.419, 0.057, 0.112, 0.032, 0.015);
  block(pack, indigo, 0, 0.163, -0.315, 0.237, 0.135, 0.024, 0.012);
  for (const s of [-1, 1])
    block(pack, 0xffecd6, s * 0.043, 0.163, -0.335, 0.052, 0.061, 0.018, 0.009);
  for (const s of [-1, 1]) {
    // Follow an ellipse just outside the torso, below the chin and inside the wing.
    const strap = Array.from({ length: 23 }, (_, i) => {
      const a = -1.21 + (i * 3.51) / 22;
      return [s * 0.419, 0.68 + 0.565 * Math.cos(a), 0.618 * Math.sin(a)];
    });
    tube(p, canvas, strap, 0.049);
    block(p, brass, s * 0.419, 0.702, 0.619, 0.127, 0.114, 0.078, 0.025);
  }
}

// Constrain each bead and its two reflections to the same ellipsoid as
// the head. Recompute the surface normal after every gaze change.
class Eye {
  constructor(head, side) {
    this.side = side;
    this.bead = group(head);
    this.normal = new T.Vector3();
    oval(this.bead, ink, 0, 0, 0, 0.091, 0.114, 0.052);
    oval(this.bead, glint, -0.023, 0.039, 0.047, 0.022, 0.023, 0.009);
    oval(this.bead, glint, 0.019, -0.019, 0.051, 0.0095, 0.01, 0.004);
  }
  look(x, y, open) {
    const a = this.side * 0.363 + 0.058 * x;
    const b = 0.065 + 0.047 * y;
    const z = 0.84 * Math.sqrt(1 - (a / 0.904) ** 2 - (b / 0.813) ** 2);
    this.bead.position.set(a, b, z);
    this.normal.set(a / 0.904 ** 2, b / 0.813 ** 2, z / 0.84 ** 2).normalize();
    this.bead.quaternion.setFromUnitVectors(forward, this.normal);
    this.bead.scale.y = open;
  }
}
const forward = new T.Vector3(0, 0, 1);
function bill(head) {
  const base = group(head, 0, -0.218, 0.788);
  const upper = oval(base, orange, 0, 0.017, 0.085, 0.321, 0.099, 0.271);
  upper.rotation.x = 0.023;
  const lower = group(base, 0, -0.012, 0.041);
  oval(lower, 0x93311c, 0, -0.017, 0.064, 0.299, 0.033, 0.261);
  oval(lower, 0xf4621c, 0, -0.056, 0.057, 0.287, 0.074, 0.239);
  for (const s of [-1, 1])
    oval(base, 0xc7531d, s * 0.084, 0.104, 0.175, 0.018, 0.011, 0.019);
  return lower;
}
export class Duck {
  constructor(scene, kind, x, y, z, size, yaw, phase) {
    this.kind = kind;
    this.phase = phase;
    this.yaw = yaw;
    this.turn = kind === "sprout" ? pi - 0.29 : -pi + 0.29;
    this.floor = y;
    this.root = group(scene, x, y, z);
    this.root.scale.setScalar(size);
    this.shadow = contact(
      scene,
      x + 0.092 * size,
      y,
      z - 0.078 * size,
      2.952 * size,
      2.31 * size,
      0.89,
    );
    const floor = (this.contact = group(scene, x, y, z));
    floor.scale.setScalar(size);
    this.footShadows = [-1, 1].map((s) =>
      contact(floor, s * 0.319, 0.002, 0.135, 0.84, 1.32, 0.95),
    );
    this.base = contact(scene, x, y + 0.001, z, 1.961 * size, 1.6 * size, 0.91);
    const torso = (this.torso = group(this.root));
    mesh(torso, body, downMaterial, 0, 0.68, 0).scale.set(0.747, 0.637, 0.702);
    if (kind !== "sprout") {
      for (const side of [-1, 0, 1]) {
        const tuft = oval(
          torso,
          plumage,
          side * 0.103,
          0.494,
          -0.625,
          0.114,
          0.116,
          0.303,
        );
        tuft.rotation.x = 0.311 + 0.11 * (1 - Math.abs(side));
        tuft.rotation.y = -0.29 * side;
      }
    }
    const head = (this.head = group(torso, 0, 1.693, 0.036));
    mesh(head, kind === "scholar" ? capped : face, downMaterial).scale.set(
      0.904,
      0.813,
      0.84,
    );
    this.beak = bill(head);
    this.wings = [];
    this.eyes = [];
    this.feet = [];
    for (const s of [-1, 1]) {
      const foot = group(this.root, s * 0.319, 0.102, 0.135);
      foot.rotation.y = s * 0.128;
      oval(foot, orange, 0, 0, 0, 0.248, 0.107, 0.391);

      this.feet.push(foot);
      const wing = group(torso, s * 0.638, 0.856, 0.051);
      oval(
        wing,
        wingColor,
        s * 0.059,
        -0.22,
        0.034,
        0.207,
        0.386,
        0.255,
      ).rotation.x = -0.34;
      this.wings.push(wing);
      this.eyes.push(new Eye(head, s));
    }
    this.accessory = { scholar, headphones, sprout }[kind](head);
    if (kind === "sprout") backpack(torso);
  }
  neck = new T.Vector2();
  pose(t, look, turn, jump, flap, dt = Infinity, action) {
    jump = action?.jump ?? jump;
    flap = action?.flap ?? flap;
    this.torso.rotation.z = action?.lean ?? 0;
    // The eyes lead. Ease the heavier head independently of the turn step.
    this.neck.lerp(look, 1 - Math.exp(-dt * (7 + this.phase * 5)));
    const beat = wave(4, t, this.phase),
      sway = wave(2, t, this.phase);
    const facing = 1 - turn;
    const stride = Math.sin(pi * turn);
    this.root.position.y = this.floor + jump * 0.23;
    this.shadow.material.opacity = 0.87 - jump * 0.49;
    this.base.material.opacity = Math.max(0, 0.86 - jump * 0.69);
    this.root.rotation.y = mix(this.yaw, this.turn, turn);
    this.contact.rotation.y = this.root.rotation.y;
    for (const shadow of this.footShadows)
      shadow.material.opacity = 0.95 - 0.63 * jump;
    this.feet.forEach(
      (f, i) =>
        (f.position.y =
          0.105 +
          stride * 0.102 * Math.max(0, (i ? 1 : -1) * Math.sin(4 * pi * turn))),
    );
    this.torso.position.y = 0.015 * beat + stride * 0.044;
    this.head.rotation.set(
      0.066 + 0.032 * beat - 0.222 * this.neck.y * facing,
      facing * (0.372 * this.neck.x - this.yaw * 0.49 + 0.023 * sway) +
        Math.sign(this.turn) * 0.322 * stride,
      0.041 * sway - 0.073 * this.neck.x * facing,
    );
    this.head.rotation.x += action?.pitch ?? 0;
    this.head.rotation.y += action?.yaw ?? 0;
    this.head.rotation.z += action?.roll ?? 0;
    this.beak.rotation.x = 0.138 * flap;
    const blink = (t * 3 + this.phase) % 1;
    const open = 1 - 0.96 * Math.exp(-(((blink - 0.52) / 0.025) ** 2));
    this.eyes.forEach((e, i) =>
      e.look(
        look.x * facing,
        look.y * facing,
        action?.wink ? (i === 0 ? 1 - 0.963 * action.wink : 1) : open,
      ),
    );
    this.wings.forEach((w, i) => {
      const outside = (i ? 1 : -1) * this.yaw <= 0;
      w.rotation.z =
        (i ? 1 : -1) *
        (0.157 +
          0.052 * beat +
          flap *
            facing *
            (outside && this.yaw !== 0 ? 0.936 : 0.351) *
            (0.851 + 0.148 * wave(21, t)));
      w.rotation.x = -0.38 + 0.117 * wave(12, t, this.phase) - 0.23 * stride;
    });
    this.accessory?.(t, turn);
  }
}
