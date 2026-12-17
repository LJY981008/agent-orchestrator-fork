// LADO fork: how the Ask tab cuts a question for display (issue #192,
// docs/LJY-PRD/adr/0019-ask-list.md). A worker's needs-input note opens with a
// one-sentence question, an optional "[risk]" mark in front, then options and
// a recommendation, then a "Background:" part the tab folds
// (backend/internal/domain/lado_ask_question.go checks the first line). A chat
// request's question is a headline over the original command, which the tab
// keeps letter for letter. Both only cut the text; no character changes.

import type { Nodes, Root } from "mdast";

export interface LadoQuestionParts {
	/** The first line without the risk mark, trimmed. */
	title: string;
	/** The first line starts with "[risk]" (any case) or "[위험]". */
	risky: boolean;
	/** From the line after the first up to the background line; empty when the note has no background line. */
	body: string;
	/** From the background line to the end; everything after the first line when the note has no background line. */
	background: string;
}

const RISK_MARK = /^(?:\[risk\]|\[위험\])/i;
const BACKGROUND_LINE = /^\s*(?:background|배경)\s*[:：]/i;

/** The first line of a note: up to the first "\n", without a trailing "\r", trimmed. */
function firstLineOf(text: string): string {
	return (text.split("\n")[0] ?? "").replace(/\r$/, "").trim();
}

/** A needs-input note cut into its title, risk mark, body and background. */
export function splitLadoQuestion(text: string): LadoQuestionParts {
	const lines = text.split("\n");
	const first = firstLineOf(text);
	const risky = RISK_MARK.test(first);
	const title = risky ? first.replace(RISK_MARK, "").trim() : first;
	const rest = lines.slice(1);
	const backgroundAt = rest.findIndex((line) => BACKGROUND_LINE.test(line));
	if (backgroundAt < 0) return { title, risky, body: "", background: rest.join("\n") };
	return { title, risky, body: rest.slice(0, backgroundAt).join("\n"), background: rest.slice(backgroundAt).join("\n") };
}

export interface LadoAskTextParts {
	/** The first line, trimmed. */
	title: string;
	/** What the folded box shows and copies; empty when the text is one line. */
	original: string;
}

/**
 * A chat request's question cut into its first line and the text the folded box
 * holds. A headline question ("<headline>\n\n<original command>") folds the
 * original after the blank line. Any other text of more than one line folds
 * whole, so the box copies the command as it was, its first line included.
 */
export function splitLadoAskText(text: string): LadoAskTextParts {
	const lines = text.split("\n");
	const title = firstLineOf(text);
	if (lines.length < 2) return { title, original: "" };
	if (lines[1]?.trim() === "") {
		let start = 1;
		while (start < lines.length && lines[start]?.trim() === "") start++;
		return { title, original: lines.slice(start).join("\n") };
	}
	return { title, original: text };
}

/**
 * A remark plugin that shows each line of a needs-input note on its own line.
 * The worker instructions put `Options:`, `Recommendation:` and `If no answer:`
 * each on a line of its own, which Markdown would join into one paragraph; this
 * turns every line break inside a paragraph into a hard break, as GitHub shows
 * issue comments. Only the rendering changes; the text stays as written.
 */
export function remarkLadoLineBreaks() {
	return (tree: Root) => {
		breakLines(tree);
	};
}

function breakLines(node: Nodes): void {
	if (!("children" in node)) return;
	const children: Nodes[] = [];
	for (const child of node.children as Nodes[]) {
		if (child.type !== "text" || !child.value.includes("\n")) {
			breakLines(child);
			children.push(child);
			continue;
		}
		child.value.split(/\r?\n/).forEach((line, index) => {
			if (index > 0) children.push({ type: "break" });
			if (line) children.push({ type: "text", value: line });
		});
	}
	(node as { children: Nodes[] }).children = children;
}

/** The plugin list the Ask tab gives a needs-input note's body and background. */
export const LADO_QUESTION_REMARK_PLUGINS = [remarkLadoLineBreaks];
