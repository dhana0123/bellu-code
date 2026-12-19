import { Navigate, Route } from "@solidjs/router";
import { SessionScreen } from "./session/screen";
import { ScannersPage } from "./scanners/page";
import { Home } from "./home/home";
import { BomPage } from "./bom/page";
import { FindingsPage } from "./findings/page";
import { SettingsShell } from "./settings/shell";
import { CustomizePage } from "./customize/page";
import { ProjectsPage } from "./projects/projects-page";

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
