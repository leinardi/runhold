/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */
import ts from 'typescript'
import { parse as parseSfc } from 'vue/compiler-sfc'
import { TEXT_ATTRIBUTES } from './textAttributes'

/** One piece of text the source would show as written, in English whatever the language. */
export interface HardcodedText {
  line: number
  text: string
}

type Report = (node: ts.Node, text: string) => void

const TEXT_NAMES: ReadonlySet<string> = new Set(TEXT_ATTRIBUTES)

const WORD = /\p{L}{2,}/u
const PHRASE = /\p{L}{2,}[,.;:!?…]?\s+\p{L}/u
// A word beside an inserted value: "${n} failed". One run into it (`is-${state}`) is a name, not text.
const JOINED_WORD = /[\s([]\p{L}{2,}[,.;:!?…)\]]*\s/u
// A capitalised word alone is how a label looks ("Standalone"); codes are written in lower case.
const LABEL = /^\p{Lu}\p{Ll}{2,}$/u
// A unit glued to a value: "${n}h". Lengths the browser reads are not text.
const GLUED_UNIT = /^(?:s|m|h|d|g|min|sec|hrs?|days?)\b/

/** The translator's first argument is a key; the values it is given may still be text. */
const TRANSLATE = /^(?:t|\$t|i18n\.global\.t)$/

/** The calls whose arguments are never text for a reader. */
const NOT_SHOWN_CALLS = /^(?:te|d|n|i18n\.global\.\w+|console\.\w+|require|import|cva|cn|clsx|matchMedia)$/
const NOT_SHOWN_METHODS = /^(?:querySelector(?:All)?|closest|matches|getElementById|addEventListener|removeEventListener|test|split|join|startsWith|endsWith|includes|indexOf|getPropertyValue|setProperty|matchMedia)$/

const isFunction = (node: ts.Expression) => ts.isArrowFunction(node) || ts.isFunctionExpression(node)

// A method is told by its name alone, whatever it is called on, which may well be text: [`…`].join().
// A callback passed to such a call is still read: addEventListener('click', () => toast.error(…)).
function shownArguments(call: ts.CallExpression): readonly ts.Expression[] {
  const callee = call.expression.getText()
  if (TRANSLATE.test(callee)) return call.arguments.slice(1)
  const method = ts.isPropertyAccessExpression(call.expression) && NOT_SHOWN_METHODS.test(call.expression.name.text)
  return method || NOT_SHOWN_CALLS.test(callee) ? call.arguments.filter(isFunction) : call.arguments
}

const COMPARISONS: ReadonlySet<ts.SyntaxKind> = new Set([
  ts.SyntaxKind.EqualsEqualsEqualsToken, ts.SyntaxKind.ExclamationEqualsEqualsToken, ts.SyntaxKind.InKeyword,
])

function isSkipped(node: ts.Node): boolean {
  return ts.isTypeNode(node) || ts.isImportDeclaration(node) || ts.isExportDeclaration(node)
    || ts.isInterfaceDeclaration(node) || ts.isTypeAliasDeclaration(node)
    || (ts.isBinaryExpression(node) && COMPARISONS.has(node.operatorToken.kind))
}

/** An object's member named like a text prop holds text: { label: 'Config' }. */
function isTextMember(node: ts.Node): node is ts.PropertyAssignment {
  return ts.isPropertyAssignment(node) && ts.isIdentifier(node.name) && TEXT_NAMES.has(node.name.text)
}

/** Whether a child is still the text its parent shows: a branch, a joined piece, not an argument. */
function carriesText(node: ts.Node): boolean {
  return ts.isConditionalExpression(node) || ts.isParenthesizedExpression(node) || ts.isTemplateExpression(node)
    || ts.isTemplateSpan(node) || ts.isAsExpression(node) || ts.isBinaryExpression(node) || ts.isExpressionStatement(node)
    || ts.isSourceFile(node)
}

function isPlus(node: ts.Node): node is ts.BinaryExpression {
  return ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.PlusToken
}

function operands(node: ts.Expression): ts.Expression[] {
  return isPlus(node) ? [...operands(node.left), ...operands(node.right)] : [node]
}

// A `+` chain reads like a template: its literals, cut where a value is inserted.
function checkChain(node: ts.BinaryExpression, single: boolean, report: Report): void {
  const pieces = ['']
  for (const operand of operands(node)) {
    if (ts.isStringLiteralLike(operand)) pieces.push(pieces.pop() + operand.text)
    else {
      pieces.push('')
      walk(operand, single, report)
    }
  }
  checkPieces(node, pieces, single, report)
}

function checkPieces(node: ts.Node, pieces: string[], single: boolean, report: Report): void {
  // A word counts beside a value only with a space between them, so the glued ends are marked.
  const ends = (piece: string, index: number) => `${index ? '\0' : ' '}${piece}${index < pieces.length - 1 ? '\0' : ' '}`
  const worded = pieces.some((piece, index) =>
    (index > 0 && GLUED_UNIT.test(piece)) || (single ? WORD.test(piece) : PHRASE.test(piece) || JOINED_WORD.test(ends(piece, index))))
  if (worded) report(node, pieces.join('…'))
}

function walk(node: ts.Node, single: boolean, report: Report): void {
  if (isSkipped(node)) return
  if (isTextMember(node)) {
    walk(node.initializer, true, report)
    return
  }
  if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
    if (single ? WORD.test(node.text) : PHRASE.test(node.text) || LABEL.test(node.text)) report(node, node.text)
    return
  }
  if (ts.isCallExpression(node)) {
    walk(node.expression, false, report)
    for (const argument of shownArguments(node)) walk(argument, false, report)
    return
  }
  if (ts.isCaseClause(node)) {
    for (const statement of node.statements) walk(statement, false, report)
    return
  }
  if (isPlus(node)) {
    checkChain(node, single, report)
    return
  }
  if (ts.isTemplateExpression(node)) {
    checkPieces(node, [node.head.text, ...node.templateSpans.map(span => span.literal.text)], single, report)
  }
  ts.forEachChild(node, child => walk(child, single && carriesText(node), report))
}

function scan(code: string, firstLine: number, single: boolean): HardcodedText[] {
  const source = ts.createSourceFile('scan.ts', code, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const found: HardcodedText[] = []
  walk(source, single, (node, text) => {
    found.push({ line: firstLine + source.getLineAndCharacterOfPosition(node.getStart()).line, text })
  })
  return found
}

interface TemplateNode {
  type: number
  loc: { start: { line: number } }
  name?: string
  arg?: { content?: string }
  exp?: { loc: { source: string; start: { line: number } } }
  content?: { loc: { source: string; start: { line: number } } }
  props?: TemplateNode[]
  children?: TemplateNode[]
}

const INTERPOLATION = 5
const DIRECTIVE = 7
const NOT_SHOWN_BINDINGS = new Set(['class', 'style', 'key', 'is', 'to', 'd', 'variant', 'size'])

function scanTemplate(node: TemplateNode): HardcodedText[] {
  const found: HardcodedText[] = []
  if (node.type === INTERPOLATION && node.content) {
    found.push(...scan(`(${node.content.loc.source})`, node.content.loc.start.line, true))
  }
  if (node.type === DIRECTIVE && node.exp && (node.name === 'bind' || node.name === 'text') && !NOT_SHOWN_BINDINGS.has(node.arg?.content ?? '')) {
    found.push(...scan(`(${node.exp.loc.source})`, node.exp.loc.start.line, node.name === 'text' || TEXT_NAMES.has(node.arg?.content ?? '')))
  }
  // A handler is statements, not one expression, so it takes no brackets.
  if (node.type === DIRECTIVE && node.exp && node.name === 'on') {
    found.push(...scan(node.exp.loc.source, node.exp.loc.start.line, false))
  }
  for (const child of [...(node.props ?? []), ...(node.children ?? [])]) found.push(...scanTemplate(child))
  return found
}

/** The English text a source file would show without asking the catalog for it. */
export function hardcodedText(fileName: string, code: string): HardcodedText[] {
  if (!fileName.endsWith('.vue')) return scan(code, 1, false)
  const { descriptor } = parseSfc(code, { filename: fileName })
  return [descriptor.scriptSetup, descriptor.script].flatMap(block => block ? scan(block.content, block.loc.start.line, false) : [])
    .concat(descriptor.template?.ast ? scanTemplate(descriptor.template.ast as unknown as TemplateNode) : [])
}
