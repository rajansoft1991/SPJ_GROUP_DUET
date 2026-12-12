import { ResourceView } from "@/components/views/resource-page";

// Drawn from the user's permissions, which load in the browser; the server cannot pre-render it.
export const instant = false;

export default function ResourcePage() {
  return <ResourceView />;
}
