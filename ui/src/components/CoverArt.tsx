import { useId } from "react";
import { figure, initials, ringPath } from "../lib/seal";

/** The seed for the server's own cover. */
export const SERVER_SEAL = "openid-connect-server";

/**
 * The same figure as a Seal, large, for a petrol cover. Without a name it
 * carries the keyhole of the logo. `broken` pulls it apart, for errors.
 *
 * public/cover.svg and public/cover-broken.svg are this component saved to a
 * file, for the pages the server renders itself. CoverArt.test.tsx checks them.
 */
export default function CoverArt({ id = SERVER_SEAL, name, broken = false, keyhole = true, className }: { id?: string; name?: string; broken?: boolean; keyhole?: boolean; className?: string }) {
  const key = useId().replace(/\W/g, "");
  const { petals, rings } = figure(id);
  const copies = Array.from({ length: petals - (broken ? 1 : 0) }, (_, i) => i);
  return (
    <svg xmlns="http://www.w3.org/2000/svg" className={className} viewBox="-100 -100 200 200" aria-hidden="true">
      <defs>
        <linearGradient id={`${key}g`} x1="0" y1="0" x2="1" y2="1">
          <stop offset=".1" stopColor="var(--engrave-1, #ff9d85)" />
          <stop offset=".9" stopColor="var(--engrave-2, #86d3ce)" />
        </linearGradient>
        {rings.map((ring, i) => <path key={i} id={`${key}r${i}`} d={ringPath(ring, petals, 98, 18)} />)}
        <mask id={`${key}m`} maskUnits="userSpaceOnUse" x="-100" y="-100" width="200" height="200">
          <g fill="none" stroke="#fff" strokeWidth=".3" strokeLinecap="round">
            {rings.map((_, i) => copies.map((copy) => <use key={`${i}-${copy}`} href={`#${key}r${i}`} transform={`rotate(${((copy * 360) / petals + (broken ? i * 28 - 20 : 0)).toFixed(2)})`} />))}
          </g>
        </mask>
      </defs>
      <rect x="-100" y="-100" width="200" height="200" fill={`url(#${key}g)`} mask={`url(#${key}m)`} />
      {name
        && <text y="9.5" textAnchor="middle" fill="#fff" fontWeight="800" fontSize="27">{initials(name)}</text>}
      {!name && keyhole && <path fill="#fff" d="M0-13a7 7 0 0 1 3 13.300L7 12H-7L-3 .300A7 7 0 0 1 0-13z" />}
    </svg>
  );
}
