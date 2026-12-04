import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { Root } from "./browser/Gate";
import { chooseClient } from "./client/adapters/choose";
import { restoreMotion } from "./motion/effects";
import "./styles/index.css";

// The theme is already on <html> (public/theme-boot.js); a saved motion choice goes on <body>.
restoreMotion();

const root = document.getElementById("root");
if (!root) throw new Error("ui: no #root element");
createRoot(root).render(
  <StrictMode>
    <Root client={chooseClient()} />
  </StrictMode>,
);
