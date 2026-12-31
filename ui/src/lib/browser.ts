// The order matters: most browsers also name the ones they are built on.
const browsers: [RegExp, string][] = [
  [/\bEdg(A|iOS|e)?\//, "Edge"],
  [/\b(OPR|OPiOS|Opera)\b/, "Opera"],
  [/\bSamsungBrowser\//, "Samsung Internet"],
  [/\b(Firefox|FxiOS)\//, "Firefox"],
  [/(Chrome|Chromium|CriOS)\//, "Chrome"],
  [/\bVersion\/\S+ .*\bSafari\//, "Safari"],
];
const systems: [RegExp, string][] = [
  [/\biPhone\b/, "iPhone"],
  [/\biPad\b/, "iPad"],
  [/\bAndroid\b/, "Android"],
  [/\bWindows\b/, "Windows"],
  [/\bCrOS\b/, "ChromeOS"],
  [/\bMac OS X\b/, "Mac"],
  [/\b(Linux|X11)\b/, "Linux"],
];
const find = (names: [RegExp, string][], text: string) => names.find(([pattern]) => pattern.test(text))?.[1];

/** "Firefox on Windows", from the text by which a browser describes itself. */
export function browserName(userAgent = ""): string {
  const browser = find(browsers, userAgent), system = find(systems, userAgent);
  if (browser && system) return `${browser} on ${system}`;
  // Something that is not a browser still gives a name, such as curl/8.7.1.
  return browser ?? system ?? /^(?!Mozilla\/)([^\s/]+)\//.exec(userAgent)?.[1] ?? "Unknown browser";
}
