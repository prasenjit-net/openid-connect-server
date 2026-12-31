/** The values of ui.theme in config.yaml, with the colours that show them off. See public/palettes.css. */
export const palettes = [
  { id: "petrol", name: "Petrol and salmon", cover: "#07383f", engrave: ["#ff9d85", "#86d3ce"] },
  { id: "cobalt", name: "Cobalt and sunflower", cover: "#16267f", engrave: ["#ffd45c", "#9db4ff"] },
  { id: "oxblood", name: "Oxblood and rose", cover: "#4d1024", engrave: ["#ffb3a7", "#e9c9ff"] },
  { id: "graphite", name: "Graphite", cover: "#1c2324", engrave: ["#f4f1ea", "#93a5a5"] },
] as const;

export type PaletteId = typeof palettes[number]["id"];

/** Colours this page. Everyone's colours come from the server. */
export function applyPalette(id: PaletteId) {
  document.documentElement.dataset.palette = id;
}
