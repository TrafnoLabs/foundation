"""Makes the files the tests read: budget.xlsx as openpyxl writes it, and
libre.xlsx, the same saved again by LibreOffice, whose files hold shared
strings, worked-out values and its own ways of saying things.

    python3 make.py            (pip install openpyxl; needs soffice)
"""
import datetime, os, shutil, subprocess, tempfile
from openpyxl import Workbook
from openpyxl.chart import BarChart, Reference
from openpyxl.comments import Comment
from openpyxl.formatting.rule import CellIsRule
from openpyxl.styles import Alignment, Border, Font, PatternFill, Side
from openpyxl.workbook.defined_name import DefinedName
from openpyxl.worksheet.datavalidation import DataValidation

here = os.path.dirname(os.path.abspath(__file__))
w = Workbook()
b = w.active
b.title = "Budget"
b.append(["Line", "Jan", "Feb", "Mar", "Total", "Share"])
for name, *months in [("Rent", 1300, 1300, 1300), ("Food", 612.4, 588.15, 640), ("Power", 120, 131.5, 98)]:
    b.append([name, *months])
for r in range(2, 5):
    b[f"E{r}"] = f"=SUM(B{r}:D{r})"
    b[f"F{r}"] = f"=E{r}/$E$5"
    b[f"F{r}"].number_format = "0.0%"
b["A5"] = "Total"
for c in "BCDE":
    b[f"{c}5"] = f"=SUM({c}2:{c}4)"
    b[f"{c}5"].border = Border(top=Side(style="thin"))
for row in b["B2:E5"]:
    for c in row:
        c.number_format = '"$"#,##0.00'
for c in b[1]:
    c.font = Font(bold=True, color="FFFFFF")
    c.fill = PatternFill("solid", fgColor="1F4E79")
    c.alignment = Alignment(horizontal="center", wrap_text=True)
b["A7"] = "Paid on"
b["B7"] = datetime.date(2027, 1, 4)
b["B7"].number_format = "m/d/yyyy"
b["A8"] = "Hourly"
b["B8"] = "=Rate*Assumptions!$B$2"
b["A9"] = "Best month"
b["B9"] = '=_xlfn.IFS(MAX(B5:D5)=B5,"Jan",MAX(B5:D5)=C5,"Feb",TRUE,"Mar")'
b["A10"] = "Not here"
b["B10"] = "=SUMPRODUCT((B2:B4>200)*{1;1;1})"
b["A11"] = "  spaces & <marks> \"kept\"\nover two lines  "
b["A12"] = True
b["A13"] = "=1/0"
b.merge_cells("A15:C15")
b["A15"] = "One heading over three"
b["B2"].comment = Comment("agreed in the lease", "somebody")
b.conditional_formatting.add("B2:D4", CellIsRule(operator="greaterThan", formula=["1000"], fill=PatternFill("solid", bgColor="FFC7CE")))
choice = DataValidation(type="list", formula1='"yes,no"')
choice.add("G2:G4")
b.add_data_validation(choice)
b.column_dimensions["A"].width = 24
b.column_dimensions["D"].hidden = True
b.row_dimensions[1].height = 30
b.freeze_panes = "B2"
chart = BarChart()
chart.add_data(Reference(b, min_col=2, min_row=1, max_row=4), titles_from_data=True)
b.add_chart(chart, "H2")
a = w.create_sheet("Assumptions")
a.append(["Rate", 85])
a.append(["Hours", 160])
w.defined_names["Rate"] = DefinedName("Rate", attr_text="Assumptions!$B$1")
h = w.create_sheet("It's hidden")
h["A1"] = "=Budget!E5"
h.sheet_state = "hidden"
w.properties.creator = "Axiom's tests"
w.save(os.path.join(here, "budget.xlsx"))

with tempfile.TemporaryDirectory() as t:
    shutil.copy(os.path.join(here, "budget.xlsx"), os.path.join(t, "in.xlsx"))
    subprocess.run(["soffice", "--headless", "--convert-to", "xlsx:Calc MS Excel 2007 XML", "--outdir", os.path.join(t, "out"), os.path.join(t, "in.xlsx")], check=True, stdout=subprocess.DEVNULL)
    shutil.copy(os.path.join(t, "out", "in.xlsx"), os.path.join(here, "libre.xlsx"))
