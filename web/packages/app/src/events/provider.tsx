import { createClient, type Event } from "@bellucode/client";
import { createContext, createSignal, onCleanup, useContext, type Accessor, type JSX } from "solid-js";

export type BelluClient = ReturnType<typeof createClient>;
export type EventListener = (event: Event) => void;
export type StreamStatus = "connecting" | "open" | "reconnecting";

interface EventsContextValue {
  /** Registers a listener for every decoded event. Returns an unsubscribe function. */
  listen: (listener: EventListener) => () => void;
  status: Accessor<StreamStatus>;
}

const ClientContext = createContext<BelluClient>();
const EventsContext = createContext<EventsContextValue>();

/** Same-origin by default; the dev proxy forwards the API to `bellu serve`. */
export function createAppClient(baseUrl = ""): BelluClient {
  return createClient({ baseUrl });
}

/** Holds the one Event_Stream connection of the app and fans events out to listeners. */
export function AppEventsProvider(props: { client: BelluClient; children: JSX.Element }) {
  const listeners = new Set<EventListener>();
  const [status, setStatus] = createSignal<StreamStatus>("connecting");

  const close = props.client.subscribe({
    onOpen: () => setStatus("open"),
    onError: () => setStatus("reconnecting"),
    onEvent: (event) => {
      for (const listener of [...listeners]) {
        try {
          listener(event);
        } catch {
          // One failing listener must not starve the others.
        }
      }
    },
  });
  onCleanup(close);

  const listen = (listener: EventListener) => {
    listeners.add(listener);
    return () => void listeners.delete(listener);
  };

  return (
    <ClientContext.Provider value={props.client}>
      <EventsContext.Provider value={{ listen, status }}>{props.children}</EventsContext.Provider>
    </ClientContext.Provider>
  );
}

export function useClient(): BelluClient {
  const client = useContext(ClientContext);
  if (!client) throw new Error("useClient must be used inside AppEventsProvider");
  return client;
}

/** The client, or undefined outside AppEventsProvider (isolated component tests). */
export function useOptionalClient(): BelluClient | undefined {
  return useContext(ClientContext);
}
export function useEvents(): EventsContextValue {
  const events = useContext(EventsContext);
  if (!events) throw new Error("useEvents must be used inside AppEventsProvider");
  return events;
}
