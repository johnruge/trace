import type { Reply } from "../src/api.ts";
import { formatDate } from "../src/format.ts";
import file from "./answers.json";
import list from "./questions.json";

export const repo = "https://github.com/johnruge/trace";
export const newIssue = `${repo}/issues/new/choose`;

type Saved = {
  savedOn: string;
  answers: Record<string, { reply: Reply; agent: unknown }>; // by question
  documents: Record<string, { company: string; form: string; filed: string; sourceUrl: string }>; // by id
};

export const saved = file as unknown as Saved;
export const questions = list;
export const savedOn = formatDate(saved.savedOn);

export function demoAddress(q: string): string {
  return `/demo?${new URLSearchParams({ q })}`;
}
