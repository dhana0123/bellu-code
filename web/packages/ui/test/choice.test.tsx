import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it } from "vitest";
import { Checkbox, Radio, Switch } from "../src";

afterEach(cleanup);

describe("brand choice controls", () => {
  it("switch toggles and reports its state", () => {
    const [on, setOn] = createSignal(false);
    render(() => <Switch aria-label="Tips" checked={on()} onChange={setOn} />);
    const sw = screen.getByRole("switch", { name: "Tips" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    expect(sw.className).toContain("bg-layer-3");
    fireEvent.click(sw);
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(sw.className).toContain("bg-primary");
  });
  it("radio and checkbox stay native inputs with brand styling", () => {
    render(() => (
      <>
        <Radio name="g" value="a" aria-label="A" />
        <Checkbox aria-label="B" />
      </>
    ));
    const radio = screen.getByLabelText("A") as HTMLInputElement;
    const box = screen.getByLabelText("B") as HTMLInputElement;
    expect(radio.type).toBe("radio");
    expect(box.type).toBe("checkbox");
    expect(radio.className).toContain("checked:border-primary");
    fireEvent.click(radio);
    expect(radio.checked).toBe(true);
  });
});
