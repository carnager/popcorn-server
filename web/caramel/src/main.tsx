import { createRoot } from "react-dom/client";
import { catalog, initialize } from "./catalog";
import "@fontsource-variable/manrope";
import "./style.css";

const root = createRoot(document.getElementById("root")!);
initialize()
  .then(async (keys) => {
    if (catalog.popcornSession) {
      const { mountNavigation } = await import("./navigation.js");
      if (!catalog.loginRequired) mountNavigation(catalog.profile!.name);
    }
    if (catalog.loginRequired) {
      const { Account } = await import("./Personal");
      root.render(<Account />);
      return;
    }
    const { App } = await import("./App");
    root.render(<App initial={keys} />);
  })
  .catch(async () => {
    const { tr } = await import("./language");
    root.render(
      <p role="alert">
        {tr("Caramel is offline.")}{" "}
        <button onClick={() => location.reload()}>{tr("Retry")}</button>
      </p>,
    );
  });
