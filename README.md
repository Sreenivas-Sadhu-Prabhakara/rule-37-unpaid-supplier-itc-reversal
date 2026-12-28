# Rule 37 Unpaid-Supplier ITC Reversal & Reclaim Tracker

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**: open-source tools for micro and small businesses in India and the Philippines.

If you take GST input tax credit on a purchase and do not pay the supplier within 180 days of the invoice date, the credit has to come back out, with interest, in your next GSTR-3B. You can take it again once you pay. This tool tracks that 180-day clock on every purchase invoice and writes the rule 37 lines of each return for you.

## What it does

- **Imports your purchase register** from a CSV file. The import is all or nothing: if any row cannot be read, nothing is imported and every bad row is listed with its line number.
- **Runs a 180-day countdown per invoice**. It shows the days left, the amount still unpaid, and the credit that will reverse if nothing more is paid by day 180.
- **Flags credits due for reversal**. For each one it works out the share to reverse, head by head: credit × unpaid amount at the end of day 180 ÷ invoice value including tax.
- **Works out the interest** under section 50. The start date is disputed, so you choose it, and the dates used are shown beside every figure.
- **Writes the GSTR-3B entry for each return period**: the table 4(B)(2) reversal and the table 4(A)(5) / 4(D)(1) re-claim, each shown exact and rounded to the rupee, plus indicative interest.
- **Re-instates the credit automatically** in the return for the period in which you record the payment. A re-claim is never placed in a return earlier than its own reversal.
- **Keeps payments append-only**. A wrong entry is fixed by a correction that supersedes it, and the original stays visible.
- **Freezes a snapshot when you mark a period filed**. If a later change, such as a payment typed in late or a different interest basis, would alter a filed return, the period is flagged with the difference. A filed figure never changes silently.
- **Keeps a calendar** of day-180 deadlines, return due dates and the two yearly dates for Rule 37A and section 16(4).
- **Exports CSV files** of the invoice clock and the GSTR-3B entries, and prints the working paper.

## Who it's for

Micro and small GST-registered businesses in India that buy on credit and stretch supplier payments, such as traders, contractors and job-work chains, and the accountants who prepare their GSTR-3B.

## The rules it implements

Every figure is in `internal/itc/rules.go` with its source. You can change filing frequency, due day, interest rate and interest basis under Settings. **Until you tick each one as checked, every output is stamped DRAFT and no period can be marked filed.**

| Rule | What the tool does | Source (checked) |
| --- | --- | --- |
| CGST Act s.16(2), second proviso; CGST Rules rule 37(1), as substituted w.e.f. 1 Oct 2022 (Notifn 19/2022-CT, amended by 26/2022-CT) | Unpaid after **180 days from the invoice date** → reverse the credit **proportionate to the amount not paid**, with interest under s.50, in the GSTR-3B for the tax period **immediately following** the 180 days. Reverse-charge supplies are excluded. | [CBIC rule 37 text](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter5/rule37_v1.00.html), read 29 Dec 2026; law check of 22 Dec 2026 |
| Rule 37(1), first and second provisos | Schedule I supplies made without consideration, and amounts added under s.15(2)(b), are deemed paid. Mark them on import. | same, 29 Dec 2026 |
| Rule 37(2) | Credit is re-availed when the supplier is paid. Part payments restore a proportionate part. | same |
| Rule 37(4) | The s.16(4) time limit does not apply to re-claims. | same |
| Circular 170/02/2022-GST (6 Jul 2022) | The reversal goes in table **4(B)(2)**. The re-claim goes in table **4(A)(5)** and is also shown in **4(D)(1)**. | [GST Council copy](https://www.gstcouncil.gov.in/sites/default/files/2024-06/cir-170-02-2022-cgst.pdf); [ICAI CA Journal](https://cajournal.icai.org/article-details/itc-reversal-and-re-availment-under-gst-gstr-3b-guide), read 29 Dec 2026 |
| CGST s.50 | Interest at **18% a year** (editable, 0–24%), per day on a 365-day year. | [taxgst.in](https://taxgst.in/november-gstr-3b-due-20-december-2026/), law check of 22 Dec 2026 |
| Interest start date: **NOT SETTLED** | No official ruling was found. You choose one of three bases: from the date the credit was taken or used; from day 181; or only if the reversal is late, from the day after that return fell due. Interest runs to the date the return was filed, or to its due date (an estimate), or to today if overdue. | law check of 22 Dec 2026: "no answer found" |
| TDS deducted from a payment: **NOT SETTLED** | Rule 37 deems only Schedule I supplies and s.15(2)(b) amounts paid. Whether income-tax or GST TDS deducted from a payment counts as paid was not found settled in any circular or ruling. The tool counts only the amount you record, and says so on the payment form. | [CBIC rule 37 text](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter5/rule37_v1.00.html); web search of 29 Dec 2026 found practitioner discussion but no circular or ruling |
| GSTR-3B due dates | Monthly: 20th of the following month. Quarterly (QRMP): 22nd or 24th depending on the State. The tool makes you pick one and does not guess your State. | [GST portal FAQ](https://tutorial.gst.gov.in/userguide/returns/GSTR3B.htm), read 29 Dec 2026 |
| CGST s.170 | Sums rounded to the nearest rupee: 50 paise and above go up, less is dropped. Shown beside the exact figure, per head, per period. | CGST Act s.170 |
| Rule 37A; s.16(4) | Calendar only. For each financial year it shows 30 September (have suppliers filed?) and 30 November (last day for that year's credit, and for Rule 37A reversals without interest). **Rule 37A reversals are not tracked.** A different event releases them. | [CBIC rule 37A](https://taxinformation.cbic.gov.in/content/html/tax_repository/gst/rules/cgst_rules/active/chapter5/rule37a_v1.00.html); law check of 22 Dec 2026 |

Conventions that are this tool's own, not the law's:

- Day 180 = invoice date + 180 days, because "from" excludes the first day (General Clauses Act s.9). Paid on day 180 counts as in time.
- A payment made after day 180, but in a period before the reversal's own return, has its re-claim carried to that return, where the two lines offset.
- The 30-day "coming up" window in the calendar.

## Install and run

Go 1.25 or later, standard library only.

```sh
go build -o rule-37-unpaid-supplier-itc-reversal .
./rule-37-unpaid-supplier-itc-reversal -addr 127.0.0.1:8080 -data ./rule-37-unpaid-supplier-itc-reversal-data.json
```

Open `http://127.0.0.1:8080/`. Download a blank template under **Import register**, fill it from your books and import it.

Tests:

```sh
gofmt -l . && go vet ./... && go test ./...
```

## Your data

Everything lives in the one JSON file named by `-data`. The file is written atomically and created with permission 0600, so only your own user account on this computer, and anyone with administrator access to it, can read it. It holds supplier GSTINs, invoice numbers and payment references. The tool makes no outbound network calls and binds to 127.0.0.1. If the file is empty, cut off or unreadable, the tool refuses to start rather than open it as an empty register. Restore your backup copy or remove the file.

## Scope and accuracy: what it does NOT do

- It is **not tax advice and files nothing**. The GSTR-3B entry is this tool's own working paper, not a portal upload format. Check every figure against your books before filing.
- Interest is **indicative**. The start date is disputed, and the tool ignores section 50's utilisation and cash-ledger rules (rule 88B) except that you can enter a later "credit used" date. It does not name the GSTR-3B table interest is paid in.
- It assumes one filing frequency for the whole register. If you moved between monthly and quarterly, earlier periods are labelled with the current frequency.
- It does not treat TDS deducted from a payment as paid. Only the amount you record counts; whether TDS counts is not settled (see the rules table).
- It does not check whether the credit was eligible in the first place, whether the supplier filed (s.16(2)(aa), rule 37A), or anything about debit or credit notes and imports.
- When a filed period changes, the tool shows the difference but does not carry it into the next return. You decide that with your practitioner.
- It covers rule 37 as substituted from 1 October 2022, not the earlier version. The CGST Amendment Bill 2026 (introduced 21 Dec 2026) is not law and is not reflected.
- Related tools: [rule-37-180-day-itc](https://github.com/sreenivas-sadhu-prabhakara/rule-37-180-day-itc) decides which supplier to pay first to protect the most credit. [gstr2b-itc-reconciler](https://github.com/sreenivas-sadhu-prabhakara/gstr2b-itc-reconciler) checks whether the supplier reported the invoice. [msme-samadhaan-delayed-payment-interest](https://github.com/sreenivas-sadhu-prabhakara/msme-samadhaan-delayed-payment-interest) covers the supplier's 45-day interest claim, which is a different law.

MIT licensed.
