import { createRoot } from "react-dom/client";
import "@xterm/xterm/css/xterm.css";
import "./styles.css";
import Root from "./Root";
createRoot(document.getElementById("root")!).render(<Root />);
