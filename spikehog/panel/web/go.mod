// Marks spikehog/panel/web as its own (empty) Go module, so `./...` in the repository skips it:
// npm packages in node_modules can ship .go files (flatted does), which are not spikehog's code.
module spikehog.invalid/panel-web

go 1.27
