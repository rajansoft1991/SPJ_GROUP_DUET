"use client";

import { useEffect } from "react";

/**
 * Sets the tab title from data that only exists in the browser (company, page name).
 * Routes also export static metadata, so the tab has a sensible title before this runs.
 * Next.js streams route metadata in after a client navigation and would overwrite the
 * title set here, so it is put back whenever <head> changes while the page is shown.
 */
export function useDocumentTitle(title: string) {
  useEffect(() => {
    document.title = title;
    const observer = new MutationObserver(() => {
      if (document.title !== title) document.title = title;
    });
    observer.observe(document.head, {
      subtree: true,
      childList: true,
      characterData: true,
    });
    return () => observer.disconnect();
  }, [title]);
}
