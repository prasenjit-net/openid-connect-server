// Brand mark — the inline sibling of public/favicon.svg, in the same colours
// in light and dark mode. An open "O" joined
// by a node (OpenID Connect) around a keyhole that doubles as a person.
export default function Logo({ size = 32 }: { size?: number }) {
  return (
    <svg className="shrink-0" width={size} height={size} viewBox="0 0 64 64" aria-hidden="true">
      <rect width="64" height="64" rx="14" fill="var(--badge)" />
      <path
        d="M49.47 27.65A18 18 0 1 1 36.35 14.53"
        fill="none"
        stroke="#fff"
        strokeWidth="5"
        strokeLinecap="round"
      />
      <circle cx="44.73" cy="19.27" r="4.5" fill="var(--engrave-1)" />
      <circle cx="32" cy="28" r="5.5" fill="#fff" />
      <path
        d="M30 30.5h4L36.5 40h-9z"
        fill="#fff"
        stroke="#fff"
        strokeWidth="2"
        strokeLinejoin="round"
      />
    </svg>
  );
}
