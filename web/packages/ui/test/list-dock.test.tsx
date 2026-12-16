import { MemoryRouter, Route, createMemoryHistory } from "@solidjs/router"
import { cleanup, render, screen } from "@solidjs/testing-library"
import { afterEach, describe, expect, it } from "vitest"
import { ListDock } from "../src/list-dock"

afterEach(cleanup)

function mount(history = createMemoryHistory()) {
  const view = render(() => (
    <MemoryRouter history={history}>
      <Route
        path="/"
        component={() => (
        <ListDock
          list={(ctx) => (
            <ul>
              {["a", "b"].map((id) => (
                <li>
                  <button onClick={() => ctx.select(id)}>open-{id}</button>
                </li>
              ))}
            </ul>
          )}
          dock={(id) => <p data-testid="dock-body">detail-{id}</p>}
        />
        )}
      />
    </MemoryRouter>
  ))
  return { history, view }
}

const flush = () => new Promise((r) => setTimeout(r, 0))

describe("ListDock", () => {
  it("shows no dock until an item is selected", () => {
    mount()
    expect(screen.queryByTestId("dock-body")).toBeNull()
  })

  it("selecting writes the item parameter and opens the dock", async () => {
    const { history } = mount()
    screen.getByText("open-a").click()
    await flush()
    expect(history.get()).toContain("item=a")
    expect(screen.getByTestId("dock-body").textContent).toBe("detail-a")
  })

  it("restores the selection on reload from the item parameter", () => {
    const history = createMemoryHistory()
    history.set({ value: "/?item=b", replace: true })
    mount(history)
    expect(screen.getByTestId("dock-body").textContent).toBe("detail-b")
  })

  it("back and forward walk through selections", async () => {
    const { history } = mount()
    screen.getByText("open-a").click()
    await flush()
    screen.getByText("open-b").click()
    await flush()
    expect(screen.getByTestId("dock-body").textContent).toBe("detail-b")
    history.go(-1)
    await flush()
    expect(screen.getByTestId("dock-body").textContent).toBe("detail-a")
    history.go(1)
    await flush()
    expect(screen.getByTestId("dock-body").textContent).toBe("detail-b")
  })

  it("close clears the item parameter", async () => {
    const { history } = mount()
    screen.getByText("open-a").click()
    await flush()
    screen.getByLabelText("Close details").click()
    await flush()
    expect(screen.queryByTestId("dock-body")).toBeNull()
    expect(history.get()).not.toContain("item=")
  })
})
