import * as T from "three";
import {
  group,
  place,
  mesh,
  oval,
  block,
  ring,
  tube,
  contact,
  flat,
  lit,
  texture,
  label,
  glow,
  randomSource,
  pi,
} from "./shapes.mjs";

const navy = 0x263354,
  page = 0xffe7b6;
function book(parent, x, y, z, yaw, w, d, c) {
  const b = group(parent, x, y, z);
  b.rotation.y = yaw;
  for (const k of [0.021, 0.205]) block(b, c, 0, k, 0, w, 0.045, d, 0.021);
  block(b, c, 0, 0.114, d / 2 - 0.019, w, 0.22, 0.096, 0.048);
  block(b, page, 0, 0.111, -0.022, w - 0.085, 0.151, d - 0.059, 0.022);
  for (const k of [-0.41, 0.41])
    block(b, 0xffb958, w * k, 0.114, d / 2 + 0.031, 0.038, 0.188, 0.012);
  contact(b, 0, 0, 0, 1.64 * w, 1.68 * d);
}
function plant(p, x, z, size) {
  const pot = group(p, x, 0, z);
  pot.scale.setScalar(size);
  contact(pot, 0, 0, 0, 2.1, 2.1);
  mesh(
    pot,
    new T.CylinderGeometry(0.46, 0.323, 0.65, 48),
    0xdb613d,
    0,
    0.33,
    0,
  );
  mesh(
    pot,
    new T.CylinderGeometry(0.49, 0.49, 0.13, 48),
    0xff945d,
    0,
    0.623,
    0,
  );
  oval(pot, 0x412833, 0, 0.68, 0, 0.455, 0.04, 0.455);
  for (let n = 0; n < 13; n++) {
    const leaf = group(pot, 0, 0.67, 0);
    leaf.rotation.y = n * 2.4;
    const stalk = group(leaf);
    stalk.rotation.x = 0.17 + 0.089 * n;
    const len = 1.42 - 0.046 * n;
    oval(
      stalk,
      [0x0e695e, 0x269571, 0x4db47e][n % 3],
      0,
      len * 0.5,
      0,
      0.196,
      len * 0.52,
      0.062,
    );
    tube(
      stalk,
      0x78c678,
      [
        [0, 0, 0.01],
        [0, len * 0.4, 0.062],
        [0, len * 0.76, 0.05],
      ],
      0.009,
    );
  }
}
export function desk(scene) {
  const rand = randomSource(19);
  const grain = texture(1536, 768, (ctx, w, h) => {
    ctx.fillStyle = "#935342";
    ctx.fillRect(0, 0, w, h);
    for (let i = 0; i < 3600; i++) {
      const v = rand() * h,
        x = rand() * w;
      ctx.strokeStyle = rand() < 0.5 ? "#59182b17" : "#ffe5b415";
      ctx.beginPath();
      ctx.moveTo(x, v);
      ctx.quadraticCurveTo(x + 93, v + rand() * 5, x + 230 * rand(), v);
      ctx.stroke();
    }
    for (let y = 0; y < h; y += 128) {
      ctx.fillStyle = "#2a153a55";
      ctx.fillRect(0, y, w, 2);
    }
  });
  const top = mesh(
    scene,
    new T.PlaneGeometry(26, 10),
    lit(0xd6c9e3, { map: grain, roughness: 0.62 }),
    0,
    0,
    1,
  );
  top.rotation.x = -pi / 2;
  book(scene, -1.987, 0, 0.12, -0.16, 1.754, 1.498, 0x2e6693);
  book(scene, -1.935, 0.23, 0.094, 0.04, 1.693, 1.432, 0xf47a32);
  book(scene, -1.996, 0.46, 0.107, -0.114, 1.657, 1.421, 0x257f7f);
  plant(scene, -3.68, -1.78, 1.52);
  plant(scene, 3.863, -1.592, 1.578);
  plant(scene, 3.869, 3.172, 0.904);
  book(scene, 1.839, 0, 3.821, -0.196, 2.16, 1.41, 0xc25937);
  book(scene, 1.778, 0.23, 3.717, -0.278, 2.073, 1.44, 0x363879);
  const pencil = group(scene, 1.824, 0.514, 3.673);
  pencil.rotation.y = -0.58;
  block(pencil, 0xffb02f, 0, 0, 0, 1.36, 0.077, 0.077, 0.015);
  block(pencil, 0xf38792, 0.689, 0, 0, 0.142, 0.079, 0.079, 0.02);
  mesh(
    pencil,
    new T.ConeGeometry(0.054, 0.19, 8),
    page,
    -0.775,
    0,
    0,
  ).rotation.z = pi / 2;
  const mug = group(scene, -2.207, 0, 2.223);
  mug.rotation.y = -0.018;
  contact(mug, 0, 0, 0, 1.626, 1.248);
  mesh(
    mug,
    new T.CylinderGeometry(0.39, 0.349, 0.824, 64),
    0x166880,
    0,
    0.416,
    0,
  );
  ring(mug, 0x166880, -0.4, 0.435, 0, 0.24, 0.073);
  ring(mug, 0x98dede, 0, 0.826, 0, 0.377, 0.024).rotation.x = pi / 2;
  oval(mug, 0x291521, 0, 0.828, 0, 0.357, 0.009, 0.357);
  label(mug, "COM1", 0xfff4dc, 0, 0.451, 0.393, 0.46, 0.17);
}
export function computerOnDesk(scene) {
  const computer = group(scene, -0.055, 0, 1.224);
  computer.rotation.y = -0.13;
  contact(computer, 0, 0, 0, 3.613, 2.625, 0.91);
  block(computer, navy, 0, 0.061, 0, 1.892, 0.122, 1.308, 0.054);
  const lid = group(computer, 0, 0.078, 0.552);
  lid.rotation.x = 0.227;
  block(lid, 0x92a0b8, 0, 0.574, 0, 1.93, 1.197, 0.107, 0.053);
  block(lid, 0x414d78, 0, 0.577, 0.041, 1.911, 1.171, 0.061, 0.03);
  const display = group(lid, 0, 0.608, 0.08);
  const badge = group(display);
  const icon = flat(0x8fffe8);
  for (let i = 0; i < 4; i++) {
    block(
      badge,
      icon,
      ((i % 2) - 0.5) * 0.188,
      (Math.floor(i / 2) - 0.5) * 0.188,
      0,
      0.157,
      0.157,
      0.028,
      0.014,
    );
  }
  badge.rotation.z = 0.09;
  glow(badge, 0x51fff3, 0, 0, 0.052, 0.802, 0.21);
  const sticker = group(lid, -0.649, 0.26, 0.076);
  sticker.rotation.z = 0.16;
  block(sticker, 0xdd6642, 0, 0, 0, 0.311, 0.182, 0.018, 0.009);
  label(sticker, "</>", 0xffeed8, 0, 0, 0.013, 0.237, 0.126);
  for (const x of [0.69, 0.75, 0.81])
    oval(lid, flat(0x85fddd), x, 0.114, 0.075, 0.014, 0.014, 0.005);
  return { root: computer, display, badge, icon };
}

// A soft distant skyline, with the glass front of the school across the quad.
export function campus(scene) {
  const rand = randomSource(221);
  const sky = texture(2048, 1024, (c, w, h) => {
    const gradient = c.createLinearGradient(0, 15, 0, 861);
    for (const [s, col] of [
      [0, "#0d1336"],
      [0.32, "#20265b"],
      [0.55, "#5b56a2"],
      [0.78, "#f1908a"],
      [1, "#233058"],
    ])
      gradient.addColorStop(s, col);
    c.fillStyle = gradient;
    c.fillRect(0, 0, w, h);
    for (let k = 0; k < 370; k++) {
      c.globalAlpha = 0.25 + 0.75 * rand();
      c.fillStyle = "#fff8cf";
      const x = rand() * w,
        y = rand() * h * 0.68;
      const r = 0.51 + rand() * 1.79;
      c.beginPath();
      c.arc(x, y, r, 0, pi * 2);
      c.fill();
      if (k % 18 === 0) {
        c.fillRect(x - 5, y - 0.52, 10, 1.04);
        c.fillRect(x - 0.52, y - 5, 1.04, 10);
      }
    }
    c.globalAlpha = 1;
    for (let i = 0; i < 45; i++) {
      const x = i * 49,
        y = 568 + rand() * 134;
      c.fillStyle = i % 2 ? "#343768" : "#423d76";
      c.fillRect(x, y, 76, 560);
      for (let row = 0; row < 15; row++)
        for (let col = 0; col < 3; col++) {
          if (rand() > 0.5) {
            c.fillStyle = rand() > 0.5 ? "#8384c6" : "#f6ad88";
            c.fillRect(x + 7 + 14 * col, y + 14 + 15 * row, 7, 7);
          }
        }
    }
  });
  mesh(
    scene,
    new T.PlaneGeometry(42, 21),
    flat(0xffffff, { map: sky }),
    2,
    1.68,
    -17,
  );
  oval(scene, flat(0xffefb2), 3.462, 3.476, -11, 0.753, 0.753, 0.753);
  glow(scene, 0xffb25e, 3.462, 3.476, -10, 4.2, 0.426);
  const school = group(scene, -2.034, 0.438, -6.46);
  school.rotation.y = 0.136;
  const facade = texture(1536, 1024, (c, w, h) => {
    const grad = c.createLinearGradient(0, 0, 0, h);
    grad.addColorStop(0, "#516698");
    grad.addColorStop(1, "#141937");
    c.fillStyle = grad;
    c.fillRect(0, 0, w, h);
    for (let i = 0; i < 12; i++)
      for (let j = 0; j < 6; j++) {
        const x = 128 * i,
          y = j * 172;
        c.fillStyle = rand() < 0.23 ? "#ffc782ae" : "#26336760";
        c.fillRect(x, y, 121, 163);
        c.fillStyle = "#1b2548";
        c.fillRect(x, y, 7, 172);
        c.fillRect(x, y, 128, 7);
        c.fillStyle = "#ffdfa933";
        c.fillRect(x + 6, y + 6, 121, 5);
        c.fillStyle = rand() > 0.65 ? "#fbe69c" : "#adbcff62";
        c.fillRect(x + 15, y + 26, 75, 6);
      }
  });
  mesh(
    school,
    new T.PlaneGeometry(6.774, 4.48),
    flat(0xffffff, { map: facade }),
    0,
    1.506,
    0,
  );
  for (const i of [-1, 1])
    block(school, flat(0x713c56), i * 3.407, 1.664, 0, 0.22, 4.677, 0.37);
  for (const y of [0.827, 2.226, 3.8])
    block(school, flat(0x171c39), 0, y, 0, 7.274, 0.16, 0.78);
  block(school, flat(0x1c2549), 0, 3.13, 0.241, 6.815, 0.776, 0.134);
  block(school, flat(0xf5884f), 0, 2.749, 0.318, 6.805, 0.044, 0.116);
  label(school, "NUS Computing", 0xffeed8, 0.058, 3.13, 0.342, 4.067, 0.581);
  for (let i = 0; i < 58; i++) {
    const x = rand() * 19 - 6;
    oval(
      scene,
      flat([0x132441, 0x162945, 0x193653, 0x1d3856][i % 4]),
      x,
      0.127 + rand() * 0.7,
      -4.615 - rand(),
      0.815,
      0.62 + rand() * 0.856,
      0.75,
    );
  }
  for (const x of [-4.6, 4.158, 10.52]) {
    block(scene, navy, x, 3, -3.261, 0.173, 10, 0.25);
  }
  block(scene, navy, 0, 0.134, -3.17, 29, 0.441, 0.51);
  const cable = Array.from({ length: 19 }, (_, i) => {
    const x = -5 + 0.563 * i;
    return [x, 4.874 + 0.045 * (x - 0.02) ** 2, -2.165];
  });
  tube(scene, 0x191737, cable, 0.019);
  for (const [i, [x, y, z]] of cable.entries()) {
    const h = 0.085 + rand() * 0.496;
    block(scene, 0x212339, x, y - h * 0.5, z, 0.032, h, 0.035);
    block(scene, 0x814428, x, y - h, z, 0.083, 0.14, 0.094);
    oval(scene, flat(0xffeda7), x, y - h - 0.131, z, 0.087, 0.128, 0.087);
    glow(
      scene,
      i % 2 ? 0xffab39 : 0xff943d,
      x,
      y - h - 0.131,
      z + 0.1,
      0.926,
      0.562,
    );
  }
  for (let i = 0; i < 45; i++) {
    const x = rand() * 14 - 5.42,
      y = 0.22 + rand() * 1.71,
      z = -3.842;
    const size = 0.014 + rand() * 0.044;
    oval(scene, flat(i % 3 ? 0xffbb79 : 0x7bdfff), x, y, z, size, size, 0.015);
    glow(scene, 0xf29c4e, x, y, z + 0.025, 0.318, 0.548);
  }
}
