import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { figure, initials } from "../lib/seal";
import CoverArt from "./CoverArt";
import Seal from "./Seal";

const draw = (id: string, name = "Portal") => renderToStaticMarkup(<Seal id={id} name={name} />);

describe("seals", () => {
  it("depend only on the ID", () => {
    expect(draw("client-1")).toBe(draw("client-1"));
    expect(draw("client-1")).not.toBe(draw("client-2"));
    expect(figure("client-1")).toMatchInlineSnapshot(`
      {
        "fill": "#0a5f6b",
        "petals": 12,
        "rings": [
          {
            "amplitude": 0.16878571492852643,
            "base": 0.76,
            "envelope": 12,
            "waves": 12,
          },
          {
            "amplitude": 0.15178921829909087,
            "base": 0.5,
            "envelope": 12,
            "waves": 12,
          },
          {
            "amplitude": 0.10687827653251589,
            "base": 0.27,
            "envelope": 12,
            "waves": 12,
          },
        ],
        "turn": 231.3264478649944,
      }
    `);
  });
  it("show the initials of the name", () => {
    expect(initials("Harbour Wiki")).toBe("H");
    expect(initials("ana maría lópez", 2)).toBe("AL");
    expect(initials("😀 App")).toBe("😀");
    expect(initials("  ")).toBe("");
  });
});

// The server's own pages can't run this code, so they load the result as a
// file. After changing the artwork, run `npm test -- -u` in ui/ to save it again.
describe("cover files for the server's pages", () => {
  it.each([["cover.svg", false], ["cover-broken.svg", true]])("%s is up to date", async (file, broken) => {
    await expect(`${renderToStaticMarkup(<CoverArt broken={broken} />)}\n`).toMatchFileSnapshot(`../../public/${file}`);
  });
});
