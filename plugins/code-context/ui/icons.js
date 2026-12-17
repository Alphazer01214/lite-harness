const paths = {
 refresh: "M3 5v5h5m13 9v-5h-5M4 10a8 8 0 0 1 14-3M20 14a8 8 0 0 1-14 3",
    repo: "M5 19V5a2 2 0 0 1 2-2h12v14H7a2 2 0 0 0 0 4h12v-4M9 7h6M9 17v5l2-1 2 1v-5",
    package: "m12 2 9 5v10l-9 5-9-5V7ZM3 7l9 5 9-5m-9 5v10M7.5 4.5l9 5",
    map: "M3 3h18v18H3zM13 3v18m0-11h8M3 15h10",
    box: "m12 2 9 5v10l-9 5-9-5V7ZM3 7l9 5 9-5m-9 5v10",
    note: "M4 3h16v13l-5 5H4zM9 8h6m-6 4h4m2 9v-5h5",
    book: "M12 6C9 4 5 4 2 5v14c3-1 7-1 10 1 3-2 7-2 10-1V5c-3-1-7-1-10 1v14",
    search: "M18.2 10.6a7.6 7.6 0 1 1-15.2 0 7.6 7.6 0 0 1 15.2 0Zm-2.1 5.5 5 5",
    help: "M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0ZM9 9a3 3 0 1 1 5.6 1.6C14 11.5 12 12 12 14m0 3v.1",
    network: "M3 9h6v6H3zm12-6h6v6h-6zm0 12h6v6h-6zM9 12h3m3-6h-1a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h1",
    file: "M5 2h9l5 5v15H5ZM13 2v6h6m-10 5h6m-6 4h4",
    folder: "M2 6a2 2 0 0 1 2-2h6l2 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2Z",
    func: "M17 4h-2c-2 0-3 1-3.5 3L9 17c-.5 2-1.5 3-3.5 3H4m3-10h9",
    code: "m7 7-5 5 5 5m10-10 5 5-5 5M14 3l-4 18",
    down: "m6 9 6 6 6-6",
    right: "m9 6 6 6-6 6",
    left: "m15 6-6 6 6 6",
    arrow: "M4 12h16m-6-6 6 6-6 6",
    select:
      "M8 3H5a2 2 0 0 0-2 2v3m13-5h3a2 2 0 0 1 2 2v3M3 16v3a2 2 0 0 0 2 2h3m5-8 8 3-4 1-1 4ZM3 12h.1M12 3h.1M21 12h.1M12 21h.1",
    expand: "M8 3H3v5m13-5h5v5M3 16v5h5m8 0h5v-5",
    shrink: "M3 8h5V3m8 0v5h5M3 16h5v5m8 0v-5h5",
    target:
      "M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM12 1v4m0 14v4M1 12h4m14 0h4m-4 0a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z",
    spark:
      "M10 4c1.2 6.4 2.6 7.8 9 9-6.4 1.2-7.8 2.6-9 9-1.2-6.4-2.6-7.8-9-9 6.4-1.2 7.8-2.6 9-9ZM19 1v6m-3-3h6",
    close: "M6 6l12 12M18 6 6 18",
    plus: "M5 12h14M12 5v14",
    check: "m4 12 5 5L20 6",
    edit: "M14 5l5 5M4 16 17 3a2 2 0 0 1 3 0l1 1a2 2 0 0 1 0 3L8 20l-5 1Z",
    copy: "M9 9h12v12H9zM15 6V3H3v12h3",
    open: "M9 4H4v16h16v-5M12 12l8-8M13 4h7v7",
    download: "M12 2v13m-5-5 5 5 5-5M4 16v5h16v-5",
    cursor: "M4 3l16 8-8 1-2 8Z",
    layers: "m12 2 10 5-10 5L2 7ZM2 12l10 5 10-5M2 17l10 5 10-5",
    list: "M9 6h12M9 12h12M9 18h12M3 6h1m-1 6h1m-1 6h1",
    trash: "M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7",
    eye: "M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Zm10 3a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z",
    eyeOff:
      "M3 3l18 18M10.6 5.2A10.8 10.8 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-3.2 4.1M6.5 6.6C3.6 8.4 2 12 2 12s3.5 7 10 7c1.7 0 3.2-.5 4.5-1.2M9.9 9.9a3 3 0 0 0 4.2 4.2",
  };
  export const icon = (name, size = 16) =>
    `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${paths[name] || paths.box}"/></svg>`;
