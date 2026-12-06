// jsdom has no ResizeObserver (jsdom 30). Import this for its side effect in a
// test file whose screens measure with one, such as radix's Slider, which
// measures its thumb on every render (videocut's 调整入点). jsdom lays nothing
// out and never resizes, so an observer that hears nothing is what a browser
// would report here. Not in the shared setup: some tests pass only while
// panels that need one fail to render.
globalThis.ResizeObserver ??= class {
  observe() {
    /* nothing resizes in jsdom */
  }
  unobserve() {
    /* nothing observed */
  }
  disconnect() {
    /* nothing observed */
  }
};
