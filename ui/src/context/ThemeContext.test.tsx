import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ThemeProvider, useTheme } from "./ThemeContext";

let defaultTheme = "auto";
let theme: string | undefined;
vi.mock("./ConfigContext", () => ({
  useConfig: () => ({ ui: { defaultTheme, theme }, version: "0.0.0" }),
}));

function Probe() {
  const { mode, resolved, setMode, setPalette } = useTheme();
  return (
    <div>
      <span data-testid="mode">{mode}</span>
      <span data-testid="resolved">{resolved}</span>
      <button onClick={() => setMode("light")}>set-light</button>
      <button onClick={() => setMode("dark")}>set-dark</button>
      <button onClick={() => setMode("auto")}>set-auto</button>
      <button onClick={() => setPalette("cobalt")}>set-cobalt</button>
      <button onClick={() => setPalette("oxblood")}>set-oxblood</button>
    </div>
  );
}

function renderTheme() {
  return render(
    <ThemeProvider>
      <Probe />
    </ThemeProvider>,
  );
}

describe("ThemeContext", () => {
  beforeEach(() => {
    defaultTheme = "auto";
    theme = undefined;
  });

  it("falls back to the server's default_theme when nothing is saved", () => {
    defaultTheme = "dark";
    renderTheme();
    expect(screen.getByTestId("mode")).toHaveTextContent("dark");
    expect(screen.getByTestId("resolved")).toHaveTextContent("dark");
  });

  it("prefers a previously saved choice over the server default", () => {
    window.localStorage.setItem("openid-connect-server-theme", "light");
    defaultTheme = "dark";
    renderTheme();
    expect(screen.getByTestId("mode")).toHaveTextContent("light");
  });

  it("updates the mode and persists it when setMode is called", async () => {
    const user = userEvent.setup();
    renderTheme();

    await user.click(screen.getByText("set-dark"));
    expect(screen.getByTestId("mode")).toHaveTextContent("dark");
    expect(screen.getByTestId("resolved")).toHaveTextContent("dark");
    expect(window.localStorage.getItem("openid-connect-server-theme")).toBe("dark");

    await user.click(screen.getByText("set-light"));
    expect(screen.getByTestId("resolved")).toHaveTextContent("light");
    expect(window.localStorage.getItem("openid-connect-server-theme")).toBe("light");
  });

  it("stamps the resolved theme onto <html data-theme>", async () => {
    const user = userEvent.setup();
    renderTheme();

    await user.click(screen.getByText("set-dark"));
    expect(document.documentElement.dataset.theme).toBe("dark");

    await user.click(screen.getByText("set-light"));
    expect(document.documentElement.dataset.theme).toBe("light");
  });

  it("uses the server's colours until others are saved in this browser", async () => {
    theme = "oxblood";
    renderTheme();
    expect(document.documentElement.dataset.palette).toBe("oxblood");

    await userEvent.click(screen.getByText("set-cobalt"));
    expect(document.documentElement.dataset.palette).toBe("cobalt");
    expect(window.localStorage.getItem("openid-connect-server-palette")).toBe("cobalt");

    // Going back to the server's colours follows the server again.
    await userEvent.click(screen.getByText("set-oxblood"));
    expect(document.documentElement.dataset.palette).toBe("oxblood");
    expect(window.localStorage.getItem("openid-connect-server-palette")).toBeNull();
  });

  it.each([["cobalt", "cobalt"], ["removed-theme", "graphite"]])("starts with the saved colours %s as %s", (saved, shown) => {
    window.localStorage.setItem("openid-connect-server-palette", saved);
    theme = "graphite";
    renderTheme();
    expect(document.documentElement.dataset.palette).toBe(shown);
  });

  it("auto mode resolves against the OS preference", async () => {
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: query.includes("dark"),
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    const user = userEvent.setup();
    renderTheme();

    await user.click(screen.getByText("set-auto"));
    expect(screen.getByTestId("resolved")).toHaveTextContent("dark");
  });
});
