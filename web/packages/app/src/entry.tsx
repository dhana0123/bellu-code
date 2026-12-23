import "@fontsource-variable/inter";
import "@fontsource/ibm-plex-mono/400.css";
import "@fontsource/ibm-plex-mono/500.css";
import "./styles/app.css";
// Loads timeline settings and sets data-timeline-width before the first render (Req 14.2).
import "./session/logic/timeline-settings";
import { render } from "solid-js/web";
import { App } from "./app";
const root = document.getElementById("root");
if (!root) throw new Error("missing #root element");
render(() => <App />, root);
