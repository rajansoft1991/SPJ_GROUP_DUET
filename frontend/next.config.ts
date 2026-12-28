import type { NextConfig } from "next";

/** The Go API. The browser only talks to this app; /api/* is forwarded so cookies stay same-origin. */
const API_URL = process.env.API_URL ?? "http://localhost:8080";

/**
 * Duet D3 (demo): the plug-in business modules this build carries, from SPJ_MODULES ("pump" when
 * unset; "" builds Common only). A module's pages are named page.mod-<code>.tsx, which Next reads as
 * pages only when the module is in this list, so a Common-only build has none of its routes, code or
 * assets. The list reaches the app as NEXT_PUBLIC_SPJ_MODULES for the menu (src/lib/modules-build.ts).
 */
const MODULES = (process.env.SPJ_MODULES ?? "pump,handling").split(",").map((s) => s.trim()).filter(Boolean);

const nextConfig: NextConfig = {
  pageExtensions: ["tsx", "ts", "jsx", "js", ...MODULES.map((m) => `mod-${m}.tsx`)],
  env: {
    NEXT_PUBLIC_SPJ_MODULES: MODULES.join(","),
    NEXT_PUBLIC_SPJ_MODULE_PUMP: MODULES.includes("pump") ? "1" : "0",
    NEXT_PUBLIC_SPJ_MODULE_HANDLING: MODULES.includes("handling") ? "1" : "0",
  },
  // The server image (frontend/Dockerfile) sets NEXT_STANDALONE=1 to get a self-contained build.
  ...(process.env.NEXT_STANDALONE === "1" ? { output: "standalone" as const } : {}),
  cacheComponents: true,
  partialPrefetching: true,
  poweredByHeader: false,
  experimental: {
    // The /api proxy below waits this long for the API: a database backup or restore can take minutes.
    proxyTimeout: 30 * 60 * 1000,
  },
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
  async rewrites() {
    return [{ source: "/api/:path*", destination: `${API_URL}/api/:path*` }];
  },
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Frame-Options", value: "DENY" },
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
        ],
      },
    ];
  },
};

export default nextConfig;
