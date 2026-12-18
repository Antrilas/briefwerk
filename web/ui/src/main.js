import { applyTheme, loadTheme } from "./lib/theme.js";
import { mount } from "svelte";
import "./app.css";
import App from "./App.svelte";

applyTheme(loadTheme());
mount(App, { target: document.getElementById("app") });
