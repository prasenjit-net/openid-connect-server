// The geometry behind seals and covers: engraved rosettes like those printed
// on passports. The figure comes only from the ID, so an app or a person looks
// the same everywhere. Changing anything here changes every seal.

interface Ring { base: number; amplitude: number; waves: number; envelope: number }
export interface Figure { petals: number; fill: string; turn: number; rings: Ring[] }

// All dark enough for white lettering.
const FILLS = ["#0a5f6b", "#b8442a", "#7b2c5e", "#8a5800", "#2a48b5", "#54691a", "#8c2038", "#33565e"];

function randomFrom(seed: string): () => number {
  let h = 2166136261;
  for (let i = 0; i < seed.length; i++) h = Math.imul(h ^ seed.charCodeAt(i), 16777619);
  return () => {
    h = (h + 0x6d2b79f5) | 0;
    let t = Math.imul(h ^ (h >>> 15), 1 | h);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export function figure(id: string): Figure {
  const random = randomFrom(id);
  const pick = <T,>(from: T[]): T => from[Math.floor(random() * from.length)];
  const petals = 5 + Math.floor(random() * 8);
  return {
    petals,
    fill: pick(FILLS),
    turn: random() * 360,
    // Waves and envelopes are multiples of the petals, so one petal's worth of
    // lines, repeated around the centre, makes the whole figure.
    rings: [
      { base: 0.76, amplitude: 0.15 + random() * 0.05, waves: petals * pick([1, 2, 3]), envelope: petals },
      { base: 0.5, amplitude: 0.13 + random() * 0.05, waves: petals * pick([1, 2]), envelope: petals * pick([1, 2]) },
      { base: 0.27, amplitude: 0.07 + random() * 0.04, waves: petals, envelope: petals },
    ],
  };
}

const TURN = 2 * Math.PI;

function curve(radiusAt: (angle: number) => number, to: number, steps: number, close = false): string {
  let path = "";
  for (let i = 0; i <= steps; i++) {
    const angle = (i / steps) * to;
    const r = radiusAt(angle);
    path += `${i ? "L" : "M"}${(r * Math.cos(angle)).toFixed(1)} ${(r * Math.sin(angle)).toFixed(1)}`;
  }
  return close ? `${path}Z` : path;
}

/** The lines of one ring, over one petal or all of them. */
export function ringPath(ring: Ring, petals: number, size: number, lines: number, whole = false): string {
  const span = whole ? TURN : TURN / petals;
  const waves = whole ? ring.waves : ring.waves / petals;
  let path = "";
  for (let i = 0; i < lines; i++) {
    const phase = (i / lines) * TURN;
    path += curve(
      (angle) => size * (ring.base + ring.amplitude * Math.sin(ring.waves * angle + phase) * (0.62 + 0.38 * Math.cos(ring.envelope * angle))),
      span,
      Math.ceil(waves * (whole ? 8 : 16)),
      whole,
    );
  }
  return path;
}

/** The scalloped edge of an app's seal. */
export function edgePath(petals: number, size: number): string {
  return curve((angle) => size * (0.95 + 0.05 * Math.cos(petals * angle)), TURN, petals * 12, true);
}

/** Up to two letters for the middle of a seal. */
export function initials(name: string, count: 1 | 2 = 1): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  const chosen = count === 2 && words.length > 1 ? [words[0], words[words.length - 1]] : words.slice(0, 1);
  return chosen.map((word) => Array.from(word)[0]).join("").toUpperCase();
}
