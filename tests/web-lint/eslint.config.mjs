export default [{
  files: ["**/*.js"],
  languageOptions: { ecmaVersion: 2023, sourceType: "script", globals: {
    window: "readonly", document: "readonly", navigator: "readonly", localStorage: "readonly", sessionStorage: "readonly", location: "readonly", history: "readonly",
    fetch: "readonly", setTimeout: "readonly", clearTimeout: "readonly", setInterval: "readonly", clearInterval: "readonly", requestAnimationFrame: "readonly", cancelAnimationFrame: "readonly",
    console: "readonly", performance: "readonly", URL: "readonly", URLSearchParams: "readonly", Blob: "readonly", File: "readonly", FileReader: "readonly", FormData: "readonly",
    KeyboardEvent: "readonly", Event: "readonly", CustomEvent: "readonly", MutationObserver: "readonly", ResizeObserver: "readonly", IntersectionObserver: "readonly",
    WebSocket: "readonly", TextEncoder: "readonly", TextDecoder: "readonly", atob: "readonly", btoa: "readonly", crypto: "readonly", caches: "readonly", self: "readonly",
    matchMedia: "readonly", createImageBitmap: "readonly", VaultNative: "readonly", getComputedStyle: "readonly", innerHeight: "readonly", innerWidth: "readonly", visualViewport: "readonly", screen: "readonly", Intl: "readonly",
    HTMLElement: "readonly", Node: "readonly", Element: "readonly", Image: "readonly", AbortController: "readonly", DOMParser: "readonly", Notification: "readonly",
    alert: "readonly", confirm: "readonly", prompt: "readonly", open: "readonly", queueMicrotask: "readonly", structuredClone: "readonly", Response: "readonly", Request: "readonly",
    Terminal: "readonly", FitAddon: "readonly", Unicode11Addon: "readonly", SearchAddon: "readonly", WebLinksAddon: "readonly", clients: "readonly", importScripts: "readonly",
    AudioWorkletNode: "readonly", AudioWorkletProcessor: "readonly", registerProcessor: "readonly", sampleRate: "readonly",
    ClipboardItem: "readonly", PointerEvent: "readonly", InputEvent: "readonly", getSelection: "readonly", scrollTo: "readonly", devicePixelRatio: "readonly", addEventListener: "readonly",
  } },
  rules: { "no-undef": "error", "no-unused-vars": "off", "no-redeclare": "error", "no-dupe-keys": "error", "no-unreachable": "warn", "no-const-assign": "error", "no-dupe-args": "error", "no-self-assign": "warn", "no-use-before-define": ["error", { functions: false, classes: false, variables: false }] },
}];
