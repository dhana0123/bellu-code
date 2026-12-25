import { lazy } from "solid-js";
import { Navigate, Route } from "@solidjs/router";
import { SessionScreen } from "./session/screen";
import { Home } from "./home/home";

// Secondary pages load on demand to keep the initial bundle small.
const ScannersPage = lazy(() => import("./scanners/page").then((m) => ({ default: m.ScannersPage })));
const BomPage = lazy(() => import("./bom/page").then((m) => ({ default: m.BomPage })));
const FindingsPage = lazy(() => import("./findings/page").then((m) => ({ default: m.FindingsPage })));
const SettingsShell = lazy(() => import("./settings/shell").then((m) => ({ default: m.SettingsShell })));
const CustomizePage = lazy(() => import("./customize/page").then((m) => ({ default: m.CustomizePage })));
const ProjectsPage = lazy(() => import("./projects/projects-page").then((m) => ({ default: m.ProjectsPage })));
export const routes = (
  <>
    <Route path="/" component={Home} />
    {/* The old title-only screen; new sessions start from the Home composer. */}
    <Route path="/new-session" component={() => <Navigate href="/" />} />
    <Route path="/session/:id" component={() => <SessionScreen />} />
    <Route path="/security/findings" component={() => <FindingsPage />} />
    <Route path="/security/bom" component={() => <BomPage />} />
    <Route path="/security/scanners" component={() => <ScannersPage />} />
    <Route path="/customize" component={() => <CustomizePage />} />
    <Route path="/projects" component={() => <ProjectsPage />} />
    <Route path="/settings/:page" component={() => <SettingsShell />} />
  </>
);
