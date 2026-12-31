import { edgePath, figure, initials, ringPath } from "../lib/seal";

/**
 * A small engraved emblem drawn from an ID. Apps have a scalloped edge and
 * people a round one. Decorative: always show the name beside it.
 */
export default function Seal({ id, name, kind = "app", size = 40 }: { id: string; name: string; kind?: "app" | "person"; size?: number }) {
  const { petals, fill, turn, rings } = figure(id);
  const large = size > 72;
  const letters = initials(name, kind === "person" ? 2 : 1);
  // Two letters are smaller than one, to fit the same middle.
  const small = letters.length > 1 ? { y: 9, fontSize: 26 } : { y: 12, fontSize: 34 };
  const lettering = large ? { y: 8, fontSize: 22 } : small;
  return (
    <svg className="shrink-0" width={size} height={size} viewBox="-50 -50 100 100" aria-hidden="true">
      {kind === "person" ? <circle r="49" fill={fill} /> : <path d={edgePath(petals, 49)} fill={fill} />}
      <g fill="none" stroke="#fff" strokeOpacity={large ? 0.75 : 0.6} strokeWidth={large ? 0.55 : 1.7} transform={`rotate(${turn.toFixed(1)})`}>
        {(large ? rings : rings.slice(0, 1)).map((ring) => <path key={ring.base} d={ringPath(ring, petals, 46, large ? 9 : 3, true)} />)}
      </g>
      <circle r={large ? 17 : 25} fill={fill} />
      <text {...lettering} textAnchor="middle" fill="#fff" fontWeight="800">{letters}</text>
    </svg>
  );
}
