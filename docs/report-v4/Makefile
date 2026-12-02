MMD := mmdc
LATEXMK := latexmk
PDFTOPPM := pdftoppm

MMD_FILES := $(wildcard diagrams/*.mmd)
MMD_PDFS  := $(MMD_FILES:.mmd=.pdf)

.PHONY: all diagrams pdf pages preview clean

all: diagrams pdf pages

diagrams/%.pdf: diagrams/%.mmd puppeteer-config.json mermaid-config.json
	$(MMD) -i $< -o $@ -p puppeteer-config.json -c mermaid-config.json -s 2

diagrams: $(MMD_PDFS)

pdf: diagrams
	$(LATEXMK) -xelatex -bibtex -interaction=nonstopmode -halt-on-error main.tex

pages:
	@uv run python -c '\
import re, subprocess, pathlib;\
aux = pathlib.Path("main.aux").read_text(encoding="utf-8", errors="ignore");\
m1 = re.search(r"\\newlabel\{body:start\}\{\{[^}]*\}\{(\d+)\}", aux);\
m2 = re.search(r"\\newlabel\{body:end\}\{\{[^}]*\}\{(\d+)\}", aux);\
total = subprocess.check_output(["pdfinfo", "main.pdf"], text=True);\
tp = re.search(r"Pages:\s+(\d+)", total).group(1);\
start_p = int(m1.group(1)) if m1 else 0;\
end_p = int(m2.group(1)) if m2 else 0;\
body_pages = (end_p - 1) if end_p > 1 else 0;\
print(f"PDF Total Pages : {tp}");\
print(f"Body Pages (Ch1-Ch7): {body_pages} (target: 40-45 for CN v4)")'

preview:
	mkdir -p preview
	rm -f preview/page-*.png
	$(PDFTOPPM) -png -r 140 main.pdf preview/page

clean:
	$(LATEXMK) -C
	rm -f main.bbl main.blg main.lof main.lot main.toc main.out main.run.xml main.bcf
