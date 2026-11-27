import * as T from "three";
import { block, flat, glow, group, mesh, oval, pi, tube } from "./shapes.mjs";

const envelope = (t) => Math.sin(pi * t) ** 2;
const segment = (t, a, b) => T.MathUtils.clamp((t - a) / (b - a), 0, 1);
function hop(t, start, end) {
  const u = segment(t, start, end);
  return 4 * u * (1 - u);
}

// These are additions to the resting pose, in radians and normalized jump
// height. A gesture owns one duck. Authentication owns the entire group.
export function gesture(kind, index, reaction) {
  if (!reaction) return null;
  const { name, t } = reaction;
  const beat = envelope(t);
  switch (name) {
    case "success": {
      const delay = 0.24 + 0.065 * index;
      const jump = hop(t, delay, delay + 0.57);
      return {
        jump: 1.45 * jump,
        flap: jump,
        pitch: -0.17 * jump,
        roll: 0.13 * (index - 1) * jump,
      };
    }
    case "rejected": {
      const shake = Math.sin(5 * pi * t) * Math.sin(pi * t);
      return {
        yaw: 0.39 * shake,
        roll: -0.09 * shake,
        pitch: 0.105 * beat,
        lean: 0.075 * shake,
      };
    }
  }
  if (name !== kind) return null;
  if (kind === "headphones") {
    const rhythm = Math.sin(6 * pi * t);
    return {
      roll: 0.31 * rhythm * Math.sin(pi * t),
      pitch: 0.12 * beat * Math.cos(12 * pi * t),
      jump: 0.44 * Math.sin(3 * pi * t) ** 2,
      flap: 0.74 * beat,
    };
  }
  if (kind === "scholar") {
    return {
      pitch: 0.305 * beat,
      roll: -0.149 * beat,
      wink: envelope(segment(t, 0.185, 0.63)),
      flap: 0.56 * beat,
    };
  }
  const jump = hop(t, 0.035, 0.51) + 0.7 * hop(t, 0.535, 0.92);
  return {
    jump: 1.27 * jump,
    flap: jump,
    roll: -0.15 * jump,
    pitch: -0.123 * jump,
  };
}

function musicalNote(parent, color) {
  const note = group(parent);
  oval(note, color, -0.046, 0, 0, 0.088, 0.061, 0.039).rotation.z = 0.4;
  block(note, color, 0.022, 0.124, 0, 0.037, 0.248, 0.034, 0.016);
  tube(
    note,
    color,
    [
      [0.022, 0.229, 0],
      [0.119, 0.16, 0],
      [0.111, 0.092, 0],
    ],
    0.021,
  );
  return note;
}
function sparkle(parent, color) {
  const star = group(parent);
  const shape = new T.Shape();
  for (let i = 0; i < 10; i++) {
    const r = i % 2 ? 0.102 : 0.206,
      x = Math.sin((i * pi) / 5) * r,
      y = Math.cos((i * pi) / 5) * r;
    if (i === 0) shape.moveTo(x, y);
    else shape.lineTo(x, y);
  }
  shape.closePath();
  mesh(star, new T.ShapeGeometry(shape), color);
  glow(star, 0xffbe45, 0, 0, 0, 0.85, 0.37);
  return star;
}
function heart(parent, color) {
  const badge = group(parent);
  const shape = new T.Shape();
  shape.moveTo(0, -0.14);
  shape.bezierCurveTo(-0.37, 0.104, -0.1, 0.222, 0, 0.075);
  shape.bezierCurveTo(0.1, 0.222, 0.37, 0.104, 0, -0.14);
  mesh(badge, new T.ShapeGeometry(shape), color);
  return badge;
}
function signal(parent, accepted) {
  const mark = group(parent, 0, 0, 0.027);
  const tint = accepted ? 0x7dffc7 : 0xff777d;
  const color = flat(tint);
  const stroke = (x, y, length, angle) => {
    const part = block(mark, color, x, y, 0, length, 0.095, 0.063, 0.031);
    part.rotation.z = angle;
  };
  if (accepted) {
    stroke(-0.121, -0.073, 0.305, -pi / 4);
    stroke(0.109, 0.032, 0.571, pi / 4);
  } else {
    for (const s of [-1, 1]) stroke(0, 0, 0.572, (s * pi) / 4);
  }
  glow(mark, tint, 0, 0, 0.047, 1.24, 0.4);
  return mark;
}

export function makeEffects(scene, laptop) {
  const gold = flat(0xffdf78),
    mint = flat(0x83ffe6),
    pink = flat(0xff8699);
  const props = {
    headphones: [
      musicalNote(scene, mint),
      musicalNote(scene, gold),
      musicalNote(scene, pink),
    ],
    scholar: [sparkle(scene, gold), sparkle(scene, gold)],
    sprout: [heart(scene, pink), heart(scene, pink)],
    success: [signal(laptop.display, true)],
    rejected: [signal(laptop.display, false)],
  };
  const confetti = Array.from({ length: 24 }, (_, i) =>
    block(scene, [mint, gold, pink][i % 3], 0, 0, 0, 0.055, 0.123, 0.021),
  );
  const all = [...Object.values(props).flat(), ...confetti];
  return (reaction) => {
    all.forEach((item) => (item.visible = false));
    laptop.badge.visible =
      reaction?.name !== "success" && reaction?.name !== "rejected";
    if (!reaction) return;
    const { name, t } = reaction;
    props[name].forEach((item, i) => {
      const age = segment(t, 0.12 * i, 0.8 + 0.1 * i);
      const side = i % 2 ? 1 : -1;
      item.visible = true;
      item.scale.setScalar(Math.sin(pi * age));
      if (name === "headphones") {
        item.position.set(
          -1.94 +
            (i === 2 ? -0.09 : 0.541 * side) +
            0.106 * Math.sin(age * 4 + i),
          2.701 + age * 0.76,
          0.895,
        );
        item.rotation.z = 0.39 * side;
      } else if (name === "scholar") {
        item.position.set(0.929 * side, 2.395 + age * 0.643, 0.86);
        item.rotation.z = side * (age - 0.5);
      } else if (name === "sprout") {
        item.position.set(1.82 + 0.535 * side, 2.75 + age * 0.689, 1.246);
        item.rotation.z = 0.251 * side;
      } else {
        item.scale.setScalar(Math.min(1, age * 6) * Math.min(1, (1 - t) * 6));
        item.rotation.z =
          name === "rejected" ? 0.155 * Math.sin(5 * pi * t) : 0;
      }
    });
    if (name === "success") {
      const age = segment(t, 0.2, 1);
      confetti.forEach((item, i) => {
        const sign = i % 2 ? 1 : -1;
        item.visible = true;
        item.position.set(
          sign * (0.52 + age * (1.2 + (i % 6) * 0.42)),
          2.45 + age * (3.25 + (i % 8) * 0.31) - 5.55 * age * age,
          1.125 + 0.11 * (i % 5),
        );
        item.rotation.set(age * 8 + i, 0, sign * age * 12 + i);
        item.scale.setScalar(Math.min(1, age * 8) * Math.min(1, (1 - age) * 5));
      });
    }
  };
}
