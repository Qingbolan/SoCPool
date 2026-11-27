export type DuckName = "headphones" | "scholar" | "sprout";
export type LoginResult = "success" | "rejected";
export type Reaction = { name: DuckName | LoginResult; t: number };
export interface Story {
  pick(x: number, y: number): DuckName | null;
  draw(
    phase: number,
    pointer: { x: number; y: number; weight: number } | null,
    turn: number,
    dt?: number,
    reaction?: Reaction,
  ): void;
  dispose(): void;
  resize(width: number): void;
}
export function createStory(
  canvas: HTMLCanvasElement,
  backdrop: string,
  width: number,
): Promise<Story>;
