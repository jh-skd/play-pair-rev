LATEXMK := latexmk
PDFTOPPM := pdftoppm

.PHONY: all pdf pages preview clean

all: pdf pages

pdf:
	$(LATEXMK) -xelatex -interaction=nonstopmode -halt-on-error main.tex
	cp main.pdf PlayPair-User-Manual.pdf

pages:
	@pdfinfo PlayPair-User-Manual.pdf | grep -E "Pages:|Page size:"
	@uv run python -c '\
import re, subprocess;\
txt = subprocess.check_output(["pdftotext", "PlayPair-User-Manual.pdf", "-"], text=True);\
cjk = re.findall(r"[\u4e00-\u9fff\u3400-\u4dbf\uf900-\ufaff]", txt);\
print(f"CJK characters found: {len(cjk)}");\
assert len(cjk) == 0, f"Unexpected CJK: {cjk[:10]}"'

preview:
	mkdir -p preview
	rm -f preview/page-*.png
	$(PDFTOPPM) -png -r 140 PlayPair-User-Manual.pdf preview/page

clean:
	$(LATEXMK) -C
	rm -f main.toc main.out main.run.xml
