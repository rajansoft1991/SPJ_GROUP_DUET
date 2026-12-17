// Test client types.
export type Mode = "a" | "b";
export type Thing = {
  id: string;
  name: string;
  note: string | null;
  mode: Mode;
  tags?: string[];
  nested: {
    x: number;
  };
};
