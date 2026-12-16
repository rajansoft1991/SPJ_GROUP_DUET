"use client";

import { useRef } from "react";
import { cn } from "@/lib/utils";
import { DropdownMenuContent } from "@/components/ui/overlay";

/** Space kept between a navigation panel and the edge of the window, in CSS pixels. */
export const NAV_MENU_EDGE = 8;

/**
 * The panel of a navigation dropdown (horizontal bar and collapsed sidebar flyout). However many
 * pages the user may open, the panel never runs past the window: its height is capped at the space
 * the browser reports between the trigger and the window's edge (Radix's available-height, so no
 * fixed desktop height), and its own list scrolls with the mouse wheel, touch or keyboard. When the
 * keyboard moves focus (arrows, Home, End, typing), the focused page is scrolled into view inside the
 * panel. Navigation only: it shows every item it is given, in order, and changes no right.
 */
export function NavMenuContent({ className, children, ...props }: React.ComponentProps<typeof DropdownMenuContent>) {
  const keyboard = useRef(false);
  return (
    <DropdownMenuContent
      collisionPadding={NAV_MENU_EDGE}
      data-nav-menu=""
      className={cn(
        "max-h-[var(--radix-dropdown-menu-content-available-height)] overflow-y-auto overscroll-contain scrollbar-thin",
        className,
      )}
      onKeyDownCapture={() => {
        keyboard.current = true;
      }}
      onPointerMoveCapture={() => {
        keyboard.current = false;
      }}
      onFocusCapture={(e) => {
        const target = e.target as HTMLElement;
        if (keyboard.current && target !== e.currentTarget) target.scrollIntoView?.({ block: "nearest" });
      }}
      {...props}
    >
      {children}
    </DropdownMenuContent>
  );
}
