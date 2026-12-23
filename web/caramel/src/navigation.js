import { html, render, useLayoutEffect } from "../../app/lib/html.js";
import { useResource } from "../../app/lib/cache.js";
import { R } from "../../app/lib/resources.js";
import { TopBarFrame } from "../../app/ui/topbar-frame.js";
import { applyAccent, savedAccent } from "../../app/lib/accent.js";
import "../../app/theme.css";
import "../../app/search.css";
import "./cinnamon.css";
import bar from "../../app/topbar.css?raw";
import layout from "./navigation.css?raw";
import { actionId } from "./catalog";
import { appPath } from "./paths";

document.title = "Cinnamon · Caramel";
document.querySelector('meta[name="theme-color"]').content = "#06090d";

function signOut() {
  sessionStorage.removeItem("lastSearch");
  sessionStorage.removeItem("lastDiscover");
  localStorage.setItem("caramel-profile-change", actionId());
  location.replace(appPath("/"));
}

function Navigation({ name }) {
  const { data } = useResource(R.me());
  useLayoutEffect(() => {
    if (data?.id) applyAccent(savedAccent(data.id));
  }, [data?.id]);
  const user = data || { username: name, caramel: true };
  return html`<${TopBarFrame} section="caramel" user=${user}
    search=${html`<slot />`} onLogout=${signOut} />`;
}

// Keep Cinnamon's navigation styles isolated. The slotted React search field
// stays in Caramel's document so keyboard shortcuts and focus restoration work.
export function mountNavigation(name) {
  const host = document.createElement("div");
  host.id = "popcorn-nav";
  document.body.prepend(host);
  const shadow = host.attachShadow({ mode: "open" });
  const styles = document.createElement("style");
  styles.textContent = layout + bar;
  shadow.append(styles);
  const mount = document.createElement("div");
  shadow.append(mount);
  render(html`<${Navigation} name=${name} />`, mount);
}
