#!/usr/bin/env python3
"""A made-up year of a household, and its figures worked out here, apart from
Axiom's code: this file knows only what Budget.md says a budget means. It
writes year.json, what somebody would type, and figures.json, what must come
out. The golden tests hold the forecast, the app, the spreadsheet and an
Excel file to those figures, to the cent.

    python3 year.py        writes both files again; review their difference
"""
import calendar, json, pathlib
from datetime import date, timedelta
from decimal import Decimal as D, ROUND_HALF_UP, ROUND_FLOOR

YEAR = 2027
FIRST, LAST = date(YEAR, 1, 1), date(YEAR, 12, 31)
cent = D("0.01")
two = lambda x: str(D(x).quantize(cent, ROUND_HALF_UP))
half = lambda x: D(x).quantize(cent, ROUND_HALF_UP)
iso = date.isoformat

# ---------------------------------------------------------------- the inputs
plan = {
    "currency": "USD", "opening": "4210.35", "openingDay": "2026-12-31",
    "incomes": [
        {"id": "job", "name": "Maple Street Studio", "kind": "hourly", "rate": "47.35", "hours": ["8", "8", "8", "8", "6.5", "0", "0"], "every": "twoWeeks", "start": "2026-12-28", "payLag": 5, "keptPercent": "23.5", "keptAmount": "41.17"},
        {"id": "lessons", "name": "Piano lessons", "kind": "fixed", "rate": "333.33", "every": "month", "start": "2027-01-01", "payLag": 0, "keptPercent": "7.65"},
        {"id": "refund", "name": "Tax refund", "kind": "once", "rate": "1183.42", "start": "2027-03-19"},
    ],
    "daysOff": [
        {"id": "newYear", "day": "2027-01-01", "name": "New Year's Day"},
        {"id": "king", "day": "2027-01-18", "name": "Martin Luther King Jr. Day"},
        {"id": "memorial", "day": "2027-05-31", "name": "Memorial Day"},
        {"id": "dentist", "day": "2027-06-10", "hours": "3.25", "name": "Dentist"},
        {"id": "independence", "day": "2027-07-05", "name": "Independence Day"},
        {"id": "saturday", "day": "2027-08-14", "name": "A Saturday, which costs nothing"},
        {"id": "labor", "day": "2027-09-06", "name": "Labor Day"},
        {"id": "thanks", "day": "2027-11-25", "paid": True, "name": "Thanksgiving Day"},
        {"id": "after", "day": "2027-11-26", "name": "The day after"},
    ],
    "paychecks": [
        {"income": "job", "period": "2027-03-08", "hours": "83.25", "note": "Six hours more"},
        {"income": "job", "period": "2027-08-09", "amount": "2100.01", "note": "A week away"},
    ],
    "lines": [
        {"id": "rent", "name": "Rent", "category": "home", "kind": "bill", "amount": "1385", "every": "month", "start": "2027-01-01"},
        {"id": "net", "name": "Internet", "category": "home", "kind": "bill", "amount": "64.99", "every": "month", "start": "2027-01-31"},
        {"id": "power", "name": "City Power", "category": "home", "kind": "bill", "amount": "118.4", "every": "twoMonths", "start": "2027-01-12"},
        {"id": "car", "name": "Car payment", "category": "car", "kind": "bill", "amount": "211.07", "every": "fourWeeks", "start": "2027-01-06"},
        {"id": "insurance", "name": "Car insurance", "category": "car", "kind": "bill", "amount": "1249.6", "every": "year", "start": "2027-03-09"},
        {"id": "food", "name": "Groceries", "category": "food", "kind": "spending", "amount": "520", "every": "month", "start": "2027-01-01"},
        {"id": "gym", "name": "Gym", "category": "fun", "kind": "bill", "amount": "39.5", "every": "month", "start": "2027-01-15", "until": "2027-08-31"},
        {"id": "trip", "name": "A trip in June", "category": "fun", "kind": "bill", "amount": "1475.25", "every": "once", "start": "2027-06-12"},
        {"id": "aside", "name": "Rainy days", "category": "", "kind": "saving", "amount": "100", "every": "twoWeeks", "start": "2027-01-08"},
    ],
    "months": [
        {"line": "food", "month": "2027-06", "amount": "347.77", "note": "Away for ten days"},
        {"line": "net", "month": "2027-04", "amount": "0"},
        {"line": "power", "month": "2027-07", "amount": "163.91"},
        {"line": "insurance", "month": "2027-09", "amount": "25"},
    ],
}
# January as the bank gave it. Every planned thing of the month came, some of
# it for another amount; the rest was bought day by day. "kept" is money put
# aside, "moved" went to another account of one's own and back.
bank = [
    ("rent", "2027-01-04", "-1385", "Oak Row Apartments", "line:rent_2027-01-01", "home"),
    ("net", "2027-01-29", "-69.99", "Fibre & Co", "line:net_2027-01-31", "home"),
    ("power", "2027-01-13", "-131.18", "City Power", "line:power_2027-01-12", "home"),
    ("car", "2027-01-06", "-211.07", "Drive Finance", "line:car_2027-01-06", "car"),
    ("gym", "2027-01-15", "-39.50", "Iron Yard", "line:gym_2027-01-15", "fun"),
    ("aside1", "2027-01-08", "-100", "To savings", "line:aside_2027-01-08", ""),
    ("aside2", "2027-01-22", "-100", "To savings", "line:aside_2027-01-22", ""),
    ("pay0", "2027-01-04", "2747.98", "Maple Street Studio", "pay:job_2026-12-14", ""),
    ("pay1", "2027-01-15", "2290.64", "Maple Street Studio", "pay:job_2026-12-28", ""),
    ("pay2", "2027-01-29", "2291.12", "Maple Street Studio", "pay:job_2027-01-11", ""),
    ("lessons", "2027-01-29", "307.83", "R. Vale", "pay:lessons_2027-01-01", ""),
    ("shop1", "2027-01-03", "-88.12", "Corner Market", "", "food"),
    ("shop2", "2027-01-11", "-143.76", "Corner Market", "", "food"),
    ("shop3", "2027-01-20", "-97.03", "Green Grocer", "", "food"),
    ("shop4", "2027-01-28", "-204.55", "Corner Market", "", "food"),
    ("shop5", "2027-01-30", "12.40", "Corner Market", "", "food"),  # brought back
    ("cinema", "2027-01-23", "-27.50", "Rialto", "", "fun"),
]
bankBalance = "4412.07"  # at the end of January
categories = [("home", "Home"), ("car", "Car"), ("food", "Food"), ("fun", "Fun")]


# --------------------------------------------------------------- the figures
def step(day, months):  # so many months on, on the last day where there is none
    y, m = divmod(day.year * 12 + day.month - 1 + months, 12)
    return date(y, m + 1, min(day.day, calendar.monthrange(y, m + 1)[1]))


def nearest(day):  # a payday on a weekend comes the Friday before
    return day - timedelta(max(0, day.weekday() - 4))


lines = {l["id"]: l for l in plan["lines"]}
month_of = lambda d: iso(d)[:7]
months = [f"{YEAR}-{m:02}" for m in range(1, 13)]
days = [FIRST + timedelta(i) for i in range((LAST - FIRST).days + 1)]
moves = {d: D(0) for d in days}
sums = {m: {"in": D(0), "out": D(0), "saved": D(0)} for m in months}

# Pay
off = {o["day"]: o for o in plan["daysOff"]}
typed = {p["period"]: p for p in plan["paychecks"]}
job = plan["incomes"][0]
usual = [D(h) for h in job["hours"]]


def job_pay(hours):
    gross = half(hours * D(job["rate"]))
    kept = half(gross * D(job["keptPercent"]) / 100 + D(job["keptAmount"]))
    return gross, kept, gross - kept


paydays = []
begin = date.fromisoformat(job["start"]) - 3 * timedelta(14)  # start is any one period's first day
while True:
    period = [begin + timedelta(i) for i in range(14)]
    day = nearest(period[-1] + timedelta(job["payLag"]))
    if day > LAST:
        break
    if day < FIRST:
        begin += timedelta(14)
        continue
    full = sum(usual[d.weekday()] for d in period)
    away = {}
    for d in period:
        o = off.get(iso(d))
        if o and not o.get("paid"):
            away[o["id"]] = min(D(o.get("hours", usual[d.weekday()])), usual[d.weekday()])
    hours = full - sum(away.values())
    gross, kept, amount = job_pay(hours)
    worked = amount
    t = typed.get(iso(begin), {})
    if "hours" in t:
        hours = D(t["hours"])
        gross, kept, amount = job_pay(hours)
    if "amount" in t:
        amount = D(t["amount"])
    row = {"id": "job_" + iso(begin), "day": iso(day), "amount": two(amount), "usual": two(worked)}
    if "amount" not in t:
        row |= {"hours": str(hours.normalize()), "gross": two(gross), "kept": two(kept)}
    paydays.append(row)
    begin += timedelta(14)
lesson = D("333.33") - half(D("333.33") * D("0.0765"))
for i, m in enumerate(months):
    first = date(YEAR, i + 1, 1)
    paydays.append({"id": "lessons_" + iso(first), "day": iso(nearest(step(first, 1) - timedelta(1))), "amount": two(lesson), "usual": two(lesson)})
paydays.append({"id": "refund_2027-03-19", "day": "2027-03-19", "amount": "1183.42", "usual": "1183.42"})
paydays.sort(key=lambda p: (p["day"], p["id"]))
for p in paydays:
    d = date.fromisoformat(p["day"])
    moves[d] += D(p["amount"])
    sums[month_of(d)]["in"] += D(p["amount"])

# What goes out: when each falls, then the months typed over
over = {(o["line"], o["month"]): D(o["amount"]) for o in plan["months"]}
every = {"month": 1, "twoMonths": 2, "year": 12}
by_line = {i: {m: D(0) for m in months} for i in lines}
for i, l in lines.items():
    start, amount = date.fromisoformat(l["start"]), D(l["amount"])
    until = min(LAST, date.fromisoformat(l.get("until") or iso(LAST)))
    falls, n = [], 0
    while True:
        if l["every"] == "once":
            d = start if n == 0 else None
        elif l["every"] in every:
            d = step(start, n * every[l["every"]])
        else:
            d = start + timedelta(n * {"twoWeeks": 14, "fourWeeks": 28}[l["every"]])
        if d is None or d > until:
            break
        falls.append(d)
        n += 1
    for m in months:
        of = [d for d in falls if month_of(d) == m]
        total = over.get((i, m), amount * len(of))
        by_line[i][m] = total
        if l["kind"] == "spending":  # evenly over the days, nothing lost in cents
            inside = [d for d in days if month_of(d) == m]
            upto = lambda k: (total * k / len(inside)).quantize(cent, ROUND_FLOOR)
            for k, d in enumerate(inside):
                moves[d] -= upto(k + 1) - upto(k)
        elif of:
            for d in of:
                moves[d] -= total / len(of)
        elif total:  # typed where it does not fall: on its usual day
            moves[step(start, months.index(m) - start.month + 1)] -= total
        sums[m]["saved" if l["kind"] == "saving" else "out"] += total

balance, closing, low = D(plan["opening"]), {}, None
for d in days:
    balance += moves[d]
    closing[month_of(d)] = balance
    if low is None or balance < low[1]:
        low = (d, balance)

# What a day off costs is the paycheck with it beside the one without
costs = {}
for o in plan["daysOff"]:
    d = date.fromisoformat(o["day"])
    begin = date.fromisoformat(job["start"])
    begin += timedelta((d - begin).days // 14 * 14)
    if o.get("paid") or iso(begin) in typed:
        costs[o["id"]] = "0.00"
        continue
    lost = lambda x: min(D(x.get("hours", 99)), usual[date.fromisoformat(x["day"]).weekday()])
    others = sum((lost(x) for x in plan["daysOff"] if x is not o and not x.get("paid") and 0 <= (date.fromisoformat(x["day"]) - begin).days < 14), D(0))
    full = 2 * sum(usual)
    costs[o["id"]] = two(job_pay(full - others)[2] - job_pay(full - others - lost(o))[2])

figures = {
    "months": [{"month": m, "in": two(s["in"]), "out": two(s["out"]), "saved": two(s["saved"]), "left": two(s["in"] - s["out"] - s["saved"]), "closing": two(closing[m]), "lines": {i: two(by_line[i][m]) for i in lines}} for m, s in sums.items()],
    "paydays": paydays,
    "low": {"day": iso(low[0]), "balance": two(low[1])},
    "costs": costs,
    "in": two(sum(s["in"] for s in sums.values())), "out": two(sum(s["out"] for s in sums.values())), "saved": two(sum(s["saved"] for s in sums.values())), "closing": two(balance),
}

# January beside the bank, and the year going on from what the bank says
spent = {c: -sum((D(b[2]) for b in bank if b[5] == c), D(0)) for c, _ in categories}
planned = {c: sum((by_line[i]["2027-01"] for i, l in lines.items() if l["category"] == c), D(0)) for c, _ in categories}
rest = [s for m, s in sums.items() if m > "2027-01"]
figures["bank"] = {
    "spent": {c: two(x) for c, x in spent.items()}, "planned": {c: two(x) for c, x in planned.items()},
    "came": two(sum((D(b[2]) for b in bank if b[4].startswith("pay:")), D(0))), "expected": two(sums["2027-01"]["in"]),
    "closing": two(D(bankBalance) + sum(s["in"] - s["out"] - s["saved"] for s in rest)),
}
here = pathlib.Path(__file__).parent
actual = {
    "asOf": "2027-01-31", "accounts": [{"id": "a", "kind": "checking", "balance": bankBalance}], "rules": [],
    "categories": [{"id": c, "name": n} for c, n in categories],
    "lines": [{"id": i, "account": "a", "day": d, "amount": a, "merchant": w, "planned": p, "said": "" if p else c} for i, d, a, w, p, c in bank],
}
write = lambda name, x: (here / name).write_text(json.dumps(x, indent=1, ensure_ascii=False) + "\n")
write("year.json", {"plan": plan, "actual": actual})
write("figures.json", figures)
