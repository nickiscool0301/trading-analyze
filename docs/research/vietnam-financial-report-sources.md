# Primary sources for a Vietnam listed-company financial-report pipeline

**Research status:** verified 2026-08-01 (Asia/Ho_Chi_Minh)  
**Scope:** primary and first-party sources only; no broker, news, finance-portal, or data-aggregator claims  
**Purpose:** define a reproducible issuer universe and seed sources for collecting financial statements, not make investment recommendations

## Conclusions

1. Use **VN30 as phase 1**, because it is a rule-based, liquid large-cap universe with an official administrator. Do not describe it as “Vietnam's 30 largest companies”: it contains 30 qualifying VNAllshare constituents selected using market-capitalization and liquidity rules, and it covers HOSE rather than every Vietnamese venue. [HOSE Ground Rules v4.0](https://staticfile.hsx.vn/Uploads/LocalFiles/ef15ff11e799483abd11677ad0443887/20250114_20241230_QD%20747%20HOSE%20Index%20Ground%20Rules.pdf)
2. Use **VN100 as phase 2**. HOSE defines VN100 as VN30 plus VNMidcap, giving 100 HOSE stocks. It is broader, but it still excludes HNX-listed and UPCoM-only companies. [HOSE February 2026 index factsheet](https://staticfile.hsx.vn/Uploads/UploadDocuments/2438018/Form_Factsheet_MCIndices_VN_T02.2026.pdf)
3. Version every universe by `announced_at`, `effective_from`, and `effective_to`. HOSE reviews constituents semi-annually in January and July, so an undated `is_vn30` flag is not defensible. [HOSE Ground Rules v4.0](https://staticfile.hsx.vn/Uploads/LocalFiles/ef15ff11e799483abd11677ad0443887/20250114_20241230_QD%20747%20HOSE%20Index%20Ground%20Rules.pdf)
4. Treat the exchange disclosure as the regulatory publication record and issuer IR as a first-party recovery/validation source. Store both when they publish the same report. Use SSC as a second regulatory channel and VSDC for identifiers and corporate actions, not as the main financial-statement repository. HOSE itself describes these source roles in its issuer-disclosure guidance. [HOSE disclosure presentation, February 2026](https://staticfile.hsx.vn/Uploads/UploadDocuments/2453338/NY_Gioi%20thieu%20ve%20CKNY%20va%20quy%20dinh%20ve%20NY%20CBTT_T2.2026.pdf)
5. Seed crawlers from durable category/search pages. Direct PDFs are artifacts to archive, not discovery endpoints: UUIDs, numeric media IDs, filenames, language variants, and session parameters are brittle.

## A defensible meaning of “top companies”

| Universe | Defensible definition | Appropriate use | Limitation |
|---|---|---|---|
| VN30 | The 30 VNAllshare constituents passing HOSE's selection process for market capitalization and liquidity | Initial ingestion and extraction pipeline; high investor relevance; manageable source count | HOSE only; not simply the 30 largest legal entities in Vietnam |
| VN100 | VN30 plus the 70 VNMidcap constituents | Phase-2 breadth while retaining an administrator-defined universe | HOSE only; materially more source variation |
| HNX30 | Thirty HNX-listed constituents under HNX's rules | Add the liquid HNX segment | Separate index and administrator workflow; not part of VN30/VN100. HNX publishes current index information and dated XLSX basket changes. [HNX index page](https://hnx.vn/co-phieu-etfs/gioi-thieu-chi-so.html), [HNX30 change effective 2026-05-04](https://hnx.vn/vi-vn/m-tin-tuc-hnx/Cong%20bo%20ty%20le%20tu%20do%20chuyen%20nhuong%20ap%20dung%20doi%20voi%20ro%20co%20phieu%20bo%20chi%20so%20HNX30%20tu%20452026-60022593-1.html) |
| Cross-venue top N | A project-defined ranking of HOSE, HNX, and UPCoM equities by dated market capitalization, with explicit liquidity, free-float, and security-status filters | A genuinely Vietnam-wide research universe | It is a proprietary universe, not an official index; rankings must be reproducible from licensed/official data |
| All public/listed/registered-trading companies | Every in-scope issuer on HOSE, HNX, and UPCoM, with OTC public companies optionally added from SSC | Eventual comprehensive coverage | “Listed” and “UPCoM registered for trading” must remain distinct; source volume and document quality vary sharply |

Recommended progression: `VN30 -> VN100 -> HNX30 + UPCoM Large -> all in-scope issuers`. Keep membership and venue as independent dimensions so a company can migrate venues without rewriting report history.

## Official index sources and the dated VN30 snapshot

### Canonical sources

| Source | What it proves | Stability and implementation note |
|---|---|---|
| [HOSE Ground Rules v4.0](https://staticfile.hsx.vn/Uploads/LocalFiles/ef15ff11e799483abd11677ad0443887/20250114_20241230_QD%20747%20HOSE%20Index%20Ground%20Rules.pdf) | Definitions, eligibility, selection, review, and maintenance rules for VN30/VN100 | Dated PDF; archive by hash and decision/version number |
| [HOSE index factsheet, February 2026](https://staticfile.hsx.vn/Uploads/UploadDocuments/2438018/Form_Factsheet_MCIndices_VN_T02.2026.pdf) | VN30 has 30 stocks, uses free-float-adjusted market capitalization and a 10% cap; VN100 combines VN30 and VNMidcap | Dated PDF; useful metadata, but the factsheet does not provide the complete constituent list |
| [HOSE index page](https://www.hsx.vn/vi/cac-bo-chi-so) | Administrator's live index landing page | Stable discovery URL; JavaScript SPA returns only “enable JavaScript” to a basic HTML client |
| [HOSE market/index page](https://www.hsx.vn/vi/du-lieu-giao-dich/quy-mo-giao-dich/bo-chi-so) | Live index-oriented market data | Stable landing route, dynamic data |
| [HOSE July 2025 constituent publication](https://staticfile.hsx.vn/Uploads/UploadDocuments/2388633/20250716%20CBTT-Danh%20muc%20thanh%20phan%20HOSE-Index%20thang%207.2025.pdf) | Example of the canonical dated full-basket publication, including shares used, rounded free float, and capitalization limits | The publication pattern is authoritative; this particular file is historical, not the current basket |

The HOSE frontend bundle currently calls an endpoint shaped like `/indicies/{id}/securities?pageIndex=...` under `https://api.hsx.vn/l/api/v1`. “indicies” is the spelling used by the site. This is a frontend-private API, not published interface documentation: language/index IDs, required headers, and behavior can change. Use it behind an adapter with fixtures and monitoring, and retain dated HOSE constituent files as the audit source.

### Working VN30 universe as of this research

The latest complete basket independently verified during this research is the 30-name basket in the KIM Growth VN30 ETF's first-party portfolio disclosures, hosted by HOSE. A [2026-06-09 disclosure](https://staticfile.hsx.vn/Uploads/UploadDocuments/2469061/20260609%20-%20FUEKIV30%20-%20CBTT%20Ket%20thuc%20GD%20hoan%20doi%2008.06.2026.pdf) provides the complete list. A later [2026-07-06 tracker portfolio file](https://staticfile.hsx.vn/Uploads/UploadDocuments/2476690/20260703%20-%20FUEKIV30%20-%20DMCK%20co%20cau%20ngay%2006.07.2026.pdf) was also located and validated as a live PDF, but was not used as canonical administrator evidence. The working list is:

`ACB, BID, BSR, CTG, FPT, GAS, GVR, HDB, HPG, LPB, MBB, MSN, MWG, PLX, SAB, SHB, SSB, SSI, STB, TCB, TPB, VCB, VHM, VIB, VIC, VJC, VNM, VPB, VPL, VRE`.

This is **primary evidence of the tracker's disclosed portfolio, not a substitute for HOSE's canonical constituent announcement**. The distinction matters around review dates. For example, the tracker's [2026-03-25 basket](https://staticfile.hsx.vn/Uploads/UploadDocuments/2446434/20260324%20-%20FUEKIV30%20-%20DMCK%20co%20cau%20ngay%2025.03.2026.pdf) contained DGC rather than BSR. The pipeline must re-resolve membership from the latest dated HOSE announcement before production ingestion, especially during January/July review windows.

The implementation now uses HOSE's official paginated index endpoint (`/l/api/v1/1/indicies/5/securities`) for canonical synchronization. The response observed on 2026-08-22 contained 30 members and included DGC rather than BSR. `collector universe sync-hose-vn30` archives all raw API pages into one content-addressed JSON evidence manifest and verifies the supplied member set before persistence. The API is a frontend-backed interface rather than a published data contract, so retain its raw pages and monitor schema changes.

## Regulatory disclosure sources

| Authority/source | Stable discovery page | Coverage and role | Access/technical notes observed 2026-08-01 |
|---|---|---|---|
| HOSE | [Issuer disclosure search](https://www.hsx.vn/vi/quy-dinh-hose/cong-bo-thong-tin), [index hub](https://www.hsx.vn/vi/cac-bo-chi-so) | HOSE-listed issuer disclosures, exchange notices, index rules and baskets | React SPA; basic GET yields an app shell. Content and attachments are served through undocumented `api.hsx.vn` services and `staticfile.hsx.vn`. `robots.txt` said `User-agent: *` and `Disallow:`. No public request-rate specification was found. |
| HNX listed market | [HNX listed disclosure search](https://www.hnx.vn/vi-vn/thong-tin-cong-bo-ny-hnx.html) | HNX-listed issuer disclosures with ticker/date/title filtering and attachments | Server-rendered/searchable pages are easier to crawl. Attachments commonly use `https://owa.hnx.vn/ftp/cims/...`; retain the landing record as provenance. |
| UPCoM | [HNX UPCoM disclosure search](https://www.hnx.vn/vi-vn/thong-tin-cong-bo-up-hnx.html), [example issuer page](https://www.upcom.hnx.vn/vi-vn/m-tim-kiem-SII.html) | Disclosures for companies registered for trading on UPCoM | The specialized `upcom.hnx.vn` hosts displayed a TLS certificate-name mismatch to strict `curl` during validation; the same central route on `www.hnx.vn` validated. Do not disable TLS verification in production. |
| SSC/UBCKNN | [SSC disclosure search](https://congbothongtin.ssc.gov.vn/faces/NewsSearch) | Public-company disclosure search across venue labels, tickers, report names, issuers, excerpts, send dates, and downloads | Oracle ADF/stateful UI. URLs containing `Adf-Window-Id`, `_afrPage`, or `_afrRedirect` are session artifacts, not seeds. Preserve cookies/view state or use a browser adapter. Conventional `/robots.txt` returned 404 during research. |
| VSDC | [VSDC site](https://vsd.vn/), [example record-date notice](https://vsd.vn/vi/ad/196809), [security-record example](https://vsd.vn/vi/s-detail/54273) | ISIN/security registration and record-date/corporate-action facts such as dividends, rights, and meetings | Valuable enrichment and event triggers, but not the canonical source for financial statements. `/vi/ad` without an ID fell through to a page-not-found route; discover records through the site/search, not by enumerating IDs. A conventional robots request returned the homepage/router fallback rather than a usable policy. |

HOSE's own February 2026 guidance assigns issuer/listed-company disclosures to HOSE, public-company and enforcement/issuance information to SSC, record-date/corporate-action information to VSDC, and company activity information to issuer websites. [HOSE disclosure presentation](https://staticfile.hsx.vn/Uploads/UploadDocuments/2453338/NY_Gioi%20thieu%20ve%20CKNY%20va%20quy%20dinh%20ve%20NY%20CBTT_T2.2026.pdf)

Both exchanges sell packaged information products. For example, HOSE lists disclosure-data products that include prospectuses and annual reports, while HNX's 2026 catalog includes index and disclosure packages. A crawler of public pages should not be treated as a licensed bulk feed; evaluate the official products before production-scale backfills. [HOSE information-service tariff](https://staticfile.hsx.vn/Uploads/UploadDocuments/2406142/Bieu%20gia%20dich%20vu%20cung%20cap%20tin.pdf), [HNX 2026 data-product catalog](https://owa.hnx.vn/ftp/PORTALNEW/FileContent/HNX_Danh%20muc%20goi%20tin%20va%20bang%20gia%20dich%20vu%20CCTT%2820260105_145538_848%29.pdf)

No examined first-party source published a numerical public rate limit. That absence is not permission for high-volume crawling. Start at one request per second per host, concurrency one, exponential backoff with jitter, conditional requests where supported, and a descriptive user agent/contact. Stop rather than bypass CAPTCHA, access challenges, or explicit denial.

## Vietnamese document taxonomy

Normalize the publisher's title but retain the original Vietnamese and attachment filename. At minimum distinguish:

| Canonical field/value | Vietnamese labels and signals |
|---|---|
| `financial_statement` | `Báo cáo tài chính`, `BCTC` |
| `period=quarter` | `quý 1/2/3/4`, `Q1/Q2/Q3/Q4`; a Q4 upload may overlap the annual period but is not automatically an audited annual statement |
| `period=interim` | `bán niên`, `6 tháng`, `giữa niên độ` |
| `period=annual` | `năm`, `niên độ`; capture non-calendar fiscal year ends |
| `scope=consolidated` | `hợp nhất` |
| `scope=separate` | `riêng`, `công ty mẹ`, `mẹ` |
| `scope=combined` | `tổng hợp` |
| `assurance=audited` | `đã kiểm toán`, `kiểm toán` |
| `assurance=reviewed` | `đã soát xét`, `soát xét` |
| `assurance=unaudited/unknown` | `chưa kiểm toán`, absent assurance wording; never infer audit status from “annual” alone |
| `annual_report` | `Báo cáo thường niên`, `BCTN`; may embed audited statements but remains a separate document type |
| `governance_report` | `Báo cáo tình hình quản trị công ty`, `Báo cáo quản trị`, often `bán niên` or `năm` |
| `explanation` | `giải trình`, especially profit changes, loss/profit reversal, qualifications, or restatement |
| `correction/replacement` | `đính chính`, `thay thế`, `bổ sung`; link to the superseded artifact rather than overwriting it |
| `disclosure_frequency` | `công bố thông tin định kỳ`, `bất thường`, `theo yêu cầu` |

The official disclosure form reproduced by BSR explicitly separates `riêng`, `hợp nhất`, and `tổng hợp` financial statements and includes explanation triggers. [BSR disclosure form example](https://bsr.com.vn/c/document_library/get_file?groupId=37629&uuid=c014b390-397e-37ec-d200-835fb25f6c7a) The governing disclosure circular is available from HOSE's official document host. [Circular 96/2020/TT-BTC](https://staticfile.hsx.vn/Uploads/LocalFiles/c79e12a5dbf749b6983b63e3242326a3/20210101_Thong%20tu%2096.2020%20TT-BTC.pdf)

## Initial VN30 company/source matrix

“Observed coverage” means years/categories visible on the first-party page during research; it is not a guarantee that every expected filing exists. HTTP results are scripted GET results with redirects enabled on 2026-08-01. A `403` means the first-party URL was found and indexed but rejected this non-browser request at the edge.

| Ticker | Issuer | Stable first-party report/IR discovery URL | Observed coverage and access note |
|---|---|---|---|
| ACB | Asia Commercial Joint Stock Bank | [Investor relations](https://acb.com.vn/nha-dau-tu) | Financial-report section and current audited/consolidated files; dynamic page; HTTP 200 |
| BID | BIDV | [Financial statements](https://bidv.com.vn/bidv/quan-he-nha-dau-tu/bao-cao-va-tai-lieu/baocaotaichinh/khac/name24) | Year filters visible from 2011 through 2026; HTTP 200; unusual legacy route, so also retain the IR parent in source configuration |
| BSR | Binh Son Refining and Petrochemical JSC | [Financial statements](https://bsr.com.vn/bao-cao-tai-chinh) | Year filters visible from 2016 through 2026; Liferay document-library UUID downloads; HTTP 200 |
| CTG | VietinBank | [Periodic reports](https://investor.vietinbank.vn/vi/periodicreports.aspx) | Dedicated periodic-report page with financial-report category; ASP.NET-style site; HTTP 200 |
| FPT | FPT Corporation | [Financial reports](https://fpt.com/en/ir/report?tab=3) | Annual archive visible from 2016; quarterly reports visible for multiple years; scripted GET HTTP 403 |
| GAS | PetroVietnam Gas JSC | [Shareholder relations](https://www.pvgas.com.vn/quan-he-co-%C4%91ong) | Current financial-statement articles and paginated shareholder archive; HTTP 200 |
| GVR | Vietnam Rubber Group JSC | [Financial statements](https://vrg.vn/en/investor-relations/financial-statements/) | Current/recent statements visible; WordPress-style archive; HTTP 200 |
| HDB | HDBank | [Financial statements](https://hdbank.com.vn/vi/investor/thong-tin-nhadau-tu/bao-cao-tai-chinh) | Dedicated financial-report category with year/type filters; HTTP 200 |
| HPG | Hoa Phat Group JSC | [Financial statements](https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh) | Current 2026 reports and archive visible; HTTP 200 |
| LPB | LPBank | [Reports](https://lpbank.com.vn/nha-dau-tu/bao-cao) | Financial statements, annual, governance, and capital-adequacy categories; 2021-2026 visible on IR hub; HTTP 200 |
| MBB | Military Commercial Joint Stock Bank | [Investor relations](https://www.mbbank.com.vn/Investor/nha-) | Periodic report sections and 2023-2026 years visible; JavaScript-driven and odd route slug; HTTP 200 |
| MSN | Masan Group Corporation | [Investor relations](https://www.masangroup.com/vi/investor-relations/) | Financial information and audited annual statements visible from 2012 through 2026; HTTP 200 |
| MWG | Mobile World Investment Corporation | [Reports](https://mwg.vn/bao-cao) | Financial, annual, governance, and other periodic reports; Next.js/dynamic data; HTTP 200 |
| PLX | Petrolimex | [Investor reports](https://petrolimex.com.vn/bao-cao-nha-dau-tu.html) | Year archive visible from 2012 through 2026; HTTP 200 |
| SAB | Sabeco | [Financial-statement archive](https://www.sabeco.com.vn/co-dong/bao-cao-tai-chinh/luu-tru) | Dedicated year pages plus archive, with material visible back to 2008; HTTP 200 |
| SHB | Saigon-Hanoi Commercial Joint Stock Bank | [Financial statements](https://www.shb.com.vn/category/nha-dau-tu/bao-cao-tai-chinh/) | WordPress category and pagination; scripted GET HTTP 403 |
| SSB | SeABank | [Financial statements](https://www.seabank.com.vn/nha-dau-tu/bao-cao-tai-chinh) | Dedicated statements page; dynamic filters; HTTP 200 |
| SSI | SSI Securities Corporation | [Financial reports](https://www.ssi.com.vn/en/investor-relation/financial-report) | Dedicated financial-report page and language variants; HTTP 200 |
| STB | Sacombank | [Investor reports](https://www.sacombank.com.vn/trang-chu/nha-dau-tu/bao-cao.html) | Report hub with categories/year filtering; HTTP 200 |
| TCB | Techcombank | [VAS financial statements](https://techcombank.com/en/investors/financial-information/financial-statements-vas) | Separate VAS/IFRS, presentations, CAR, and annual-report routes listed in the [official sitemap](https://techcombank.com/en/sitemap); dynamic document list; HTTP 200 |
| TPB | TPBank | [Financial statements](https://tpb.vn/nha-dau-tu/bao-cao-tai-chinh) | Year archive visible from 2010 through 2026; HTTP 200 |
| VCB | Vietcombank | [Current investor hub](https://vietcombank.com.vn/vi-VN/Nha-dau-tu) | Current hub is dynamic and returned HTTP 200; first-party media paths expose reports. The older [investor archive](https://portal.vietcombank.com.vn/Investors/Pages/home.aspx) is search-indexed but timed out to the scripted GET, so it is a browser/manual fallback rather than a reliable crawler seed |
| VHM | Vinhomes JSC | [Financial statements](https://vinhomes.vn/en/bao-cao-tai-chinh) | Dedicated statements route; scripted GET HTTP 403 |
| VIB | Vietnam International Commercial Joint Stock Bank | [Disclosure archive](https://www.vib.com.vn/vn/nha-dau-tu/cong-bo-thong-tin) | Disclosure years visible from 2010 through 2026; IBM/WebSphere-style dynamic controls; HTTP 200 |
| VIC | Vingroup JSC | [Financial statements](https://vingroup.net/en/investor-relations/financial-statement) | Year archive visible from 2012 through 2026; scripted GET HTTP 403 |
| VJC | Vietjet Aviation JSC | [Quarterly financial statements](https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-quy), [audited financial statements](https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-kiem-toan) | Separate first-party quarterly, audited, and annual-report categories; files under `File_Upload/financial-information/...`; HTTP 200 on IR site |
| VNM | Vinamilk | [Financial reports](https://www.vinamilk.com.vn/en/investor/reports/financial/) | Current/recent reports visible; URL normalized to no trailing slash; site migration/filter behavior means historical completeness needs audit; HTTP 200 |
| VPB | VPBank | [Investor relations](https://www.vpbank.com.vn/en/quan-he-nha-) | Financial-report section on current IR hub; odd route slug and dynamic content; HTTP 200 |
| VPL | Vinpearl JSC | [Financial statements](https://vinpearl.com/en/bao-cao-tai-chinh) | At least 2024-2026 visible; scripted GET HTTP 403 |
| VRE | Vincom Retail JSC | [Financial statements and presentations](https://ir.vincom.com.vn/en/financial-statements-presentations/) | Dedicated archive with year pages, including [2026](https://ir.vincom.com.vn/en/2026-3/); HTTP 200 |

### Stable pages versus brittle artifacts

**Use as crawler seeds:** the matrix URLs, exchange/SSC search pages, issuer report-category pages, and dated index announcement pages. These retain semantic meaning even when individual documents change.

**Archive but do not seed from:**

- HOSE/static-file numeric paths such as the [February 2026 factsheet](https://staticfile.hsx.vn/Uploads/UploadDocuments/2438018/Form_Factsheet_MCIndices_VN_T02.2026.pdf).
- HNX attachment paths such as this [annual-report PDF](https://owa.hnx.vn/ftp/cims/2026/4_W2/000000016122553_CBTT_Bao_cao_thuong_nien_MT_Gas_2025fn.pdf).
- Liferay UUID paths such as the [BSR form example](https://bsr.com.vn/c/document_library/get_file?groupId=37629&uuid=c014b390-397e-37ec-d200-835fb25f6c7a).
- Issuer media paths such as this [Vietcombank 2024 annual report](https://www.vietcombank.com.vn/-/media/Project/VCB-Sites/VCB/Nha-Dau-tu/Files/BC-dinh-ky/BC-thuong-nien/2024/VN_VCB-Annual-Report-2024_Full_250426_FN_compressed.pdf) or [Vietjet quarterly statement](https://ir.vietjetair.com/File_Upload/financial-information/financial-reports/2025/Separate%20Q1.2025.pdf).
- Any SSC URL containing ADF window/page/redirect state.

An artifact URL can remain reachable for years, but its path is publisher implementation detail. Persist the discovery-page URL, artifact URL, retrieval timestamp, final redirect URL, response headers, byte length, MIME/magic-byte result, and SHA-256 together.

## Source discovery and ingestion strategy

### Discovery order

1. Fetch the latest official dated index announcement and compare its effective period with the stored universe. Alert on additions, removals, ticker changes, and missing canonical evidence.
2. For each issuer-period, query its exchange disclosure source by ticker, date range, and normalized title tokens.
3. Query SSC as a second regulatory record. Do not assume duplicate timestamps or filenames match.
4. Crawl the issuer's stable IR category to recover language variants, presentations, corrected files, or history not exposed by the exchange UI.
5. Enrich identities and corporate-action context from VSDC.
6. Escalate unresolved gaps to a manual review queue; never silently convert “not discovered” into “not filed”.

### Suggested source-adapter contract in Go

```go
type SourceAdapter interface {
	Discover(ctx context.Context, issuer Issuer, window DateWindow) ([]Candidate, error)
	Fetch(ctx context.Context, candidate Candidate) (Artifact, error)
}

type Candidate struct {
	Source          string
	IssuerID        string
	Ticker          string
	PublishedAt     time.Time
	LandingURL      string
	ArtifactURL     string
	OriginalTitle   string
	OriginalCategory string
}
```

Keep source-specific pagination, ADF state, SPA APIs, cookies, and parsing inside adapters. The orchestration layer should only know candidates, artifacts, checkpoints, retry classes, and provenance.

### Validation, identity, and deduplication

- Identify issuers with an internal immutable ID plus ticker history, venue history, legal name history, and ISIN where available. Never use ticker alone as a permanent key.
- Validate downloads with GET rather than HEAD because publisher behavior differs. Require successful status, acceptable size, and file magic bytes; HTML with a `.pdf` suffix is a failed download.
- Virus-scan and quarantine payloads before parsing. Preserve original bytes in immutable object storage.
- Compute SHA-256 for byte-level deduplication. Also use a semantic key such as `(issuer_id, fiscal_period_end, period_kind, scope, assurance, language, version)`.
- Preserve corrected/replacement filings as new versions with `supersedes_artifact_id`; do not mutate history.
- Record both publisher time and retrieval time. Normalize to UTC while retaining the source timezone/string.
- Compare regulatory and IR copies by hash. Equal bytes become two provenance records for one artifact; different bytes require classification or review.
- Treat a bilingual PDF and separate Vietnamese/English PDFs as related renditions, not duplicates solely because their period matches.

### Scheduling and historical coverage

- Run lightweight incremental discovery daily, with denser polling around quarterly, reviewed-interim, and audited-annual filing seasons.
- Backfill newest-to-oldest by issuer and stop only after the stable page's pagination/year filters are exhausted, not after an arbitrary year count.
- Save per-source cursors and content fingerprints so a full HTML page need not be reparsed when unchanged.
- Maintain a completeness ledger by expected document class. Banks and securities companies can have additional prudential/sector reports; do not force every issuer into one identical expectation template.
- Keep an explicit `coverage_start_observed` and `coverage_end_observed` per source. “Website begins in 2012” means only that the visible archive starts there, not that the issuer had no earlier filings.

## Known constraints and follow-up checks

- **Current VN30 authority gap:** resolve and archive the latest HOSE July 2026 constituent announcement before calling the working basket canonical. Tracker evidence is suitable to build the initial adapter/source matrix, not to certify index membership.
- **Dynamic/private APIs:** HOSE SPA, MWG, and several bank sites render document data client-side. Endpoint extraction can bootstrap an adapter, but contract tests and fallback browser-based discovery are required.
- **Stateful SSC:** Oracle ADF view state, cookies, and postbacks make naive URL pagination brittle. Prefer a documented feed if SSC offers one; otherwise isolate browser/state logic and rate-limit it.
- **Edge controls:** FPT, SHB, Vinhomes, Vingroup, and Vinpearl returned 403 to the scripted validation GET while their first-party pages remained discoverable. Do not attempt to bypass controls; use permitted browser access, exchange copies, or obtain publisher permission.
- **TLS:** the specialized UPCoM host showed a certificate-name mismatch to strict clients. Use the equivalent `www.hnx.vn` route and keep certificate verification enabled.
- **Robots and terms:** only HOSE exposed a conventional permissive robots file in this review. HNX and SSC returned no conventional policy; VSDC routed the path to HTML. Recheck before deployment and separately review site terms and official data licensing.
- **History:** issuer archives vary from recent years to more than a decade and can be incomplete after site migrations. Regulatory backfill and gap reporting are mandatory.

## Recommended first implementation slice

Build four adapters first: HOSE index membership, HOSE disclosures, generic static IR pages, and one dynamic IR site. Ingest the latest audited annual, reviewed interim, and latest quarterly consolidated/separate statements for five structurally different issuers (`ACB`, `BSR`, `FPT`, `HPG`, `VIC`). This exposes banking, industrial, Liferay, static archive, dynamic rendering, bilingual, and 403/fallback behaviors before scaling to all 30.

The first milestone is successful when every stored artifact can answer: **which dated universe included the issuer, which first-party page discovered the file, when it was published and retrieved, what report period/scope/assurance/language it represents, whether another first-party source supplied the same bytes, and which newer filing superseded it.**
