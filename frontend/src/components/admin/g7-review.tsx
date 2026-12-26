"use client";

import { MapPin } from "lucide-react";
import { useAdmin } from "@/lib/admin";
import { EmptyState, Table, TD, TH, THead, TR } from "@/components/ui/controls";
import { Badge, Card, CardBody, CardHeader } from "@/components/ui/display";
import { formatDate, Loaded } from "./shared";

/*
 * DUET-FIX 10: the cases the G7 conversion (company-owned locations) did not decide by itself.
 * Read-only: nothing here changes a location or a branch. Each case is fixed, if at all, one by one
 * on the location and branch pages.
 */

export type G7ReviewEntry = {
  kind:
    | "shared_split"
    | "unlinked"
    | "drift"
    | "left_deleted_in_use"
    | "left_other_group"
    | string;
  detail: string;
  locationId: string | null;
  code: string;
  name: string;
  company: string;
  retired: boolean;
  deleted: boolean;
  copies: { locationId: string; company: string; code: string; name: string }[];
};

export const G7_KIND_LABEL: Record<string, string> = {
  shared_split: "Split between companies",
  unlinked: "No branch uses it",
  drift: "Branch differs from its location",
  left_deleted_in_use: "Deleted but still in use",
  left_other_group: "Another group uses it",
};

export function G7LocationReview() {
  const list = useAdmin<{
    entries: G7ReviewEntry[];
    convertedAt: string | null;
  }>("group/location-review");
  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="Locations to review"
        description="When each company got its own locations, these cases were kept as they were and listed here. Nothing on this list changes by itself; check each one and correct it, if needed, on the location or branch page."
      />
      <Loaded query={list} rows={2}>
        {(data) =>
          data.entries.length === 0 ? (
            <CardBody>
              <EmptyState icon={<MapPin />} title="Nothing to review">
                {data.convertedAt
                  ? `Every location was converted cleanly on ${formatDate(data.convertedAt)}.`
                  : "The group's locations have not been converted yet."}
              </EmptyState>
            </CardBody>
          ) : (
            <Table aria-label="Locations to review">
              <THead>
                <tr>
                  <TH>Case</TH>
                  <TH>Location</TH>
                  <TH>Company</TH>
                  <TH>What was found</TH>
                </tr>
              </THead>
              <tbody>
                {data.entries.map((e, i) => (
                  <TR
                    key={`${e.kind}-${e.locationId ?? i}-${i}`}
                    data-g7-kind={e.kind}
                  >
                    <TD>
                      <Badge
                        tone={
                          e.kind === "drift" || e.kind.startsWith("left_")
                            ? "warning"
                            : "outline"
                        }
                      >
                        {G7_KIND_LABEL[e.kind] ?? e.kind}
                      </Badge>
                    </TD>
                    <TD>
                      <div className="font-medium">
                        {e.name || "Location not visible"}
                      </div>
                      <code className="text-[0.75rem] text-muted-foreground">
                        {e.code}
                      </code>
                      {e.retired && (
                        <div className="text-[0.75rem] text-muted-foreground">
                          Kept as history
                        </div>
                      )}
                      {e.deleted && (
                        <div className="text-[0.75rem] text-muted-foreground">
                          In the recycle bin
                        </div>
                      )}
                    </TD>
                    <TD className="text-[0.8125rem]">
                      {e.copies.length > 0 ? (
                        <ul>
                          {e.copies.map((c) => (
                            <li key={c.locationId}>
                              {c.company}: {c.code} {c.name}
                            </li>
                          ))}
                        </ul>
                      ) : (
                        e.company || "Unassigned"
                      )}
                    </TD>
                    <TD className="max-w-80 text-[0.8125rem]">{e.detail}</TD>
                  </TR>
                ))}
              </tbody>
            </Table>
          )
        }
      </Loaded>
    </Card>
  );
}
