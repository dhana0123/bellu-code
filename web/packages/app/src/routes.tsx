import { Route } from "@solidjs/router";
import { SessionScreen } from "./session/screen";
import { ScannersPage } from "./scanners/page";
import { Home } from "./home/home";
import { NewSession } from "./new-session/new-session";
import { BomPage } from "./bom/page";
import { FindingsPage } from "./findings/page";
import { SettingsShell } from "./settings/shell";
import { CustomizePage } from "./customize/page";

export const routes = (
  <>
    <Route path="/" component={Home} />
    <Route path="/new-session" component={NewSession} />
    <Route path="/session/:id" component={() => <SessionScreen />} />
    <Route path="/security/findings" component={() => <FindingsPage />} />
    <Route path="/security/bom" component={() => <BomPage />} />
    <Route path="/security/scanners" component={() => <ScannersPage />} />
    <Route path="/customize" component={() => <CustomizePage />} />
    <Route path="/settings/:page" component={() => <SettingsShell />} />
  </>
);
