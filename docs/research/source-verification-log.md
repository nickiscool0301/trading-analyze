# Source Verification Log

Live source checks run 2026-08-02 (Asia/Ho_Chi_Minh) with:
`LIVE_SOURCES=1 go test ./internal/adapters -run TestLiveVN30Seeds -count=1 -v`

The smoke test used the configured transparent crawler user agent, one source at a time, one bounded GET per source, robots policy, a 45-second per-source context, and at most 1 MiB of response inspection. It did not fetch report artifacts in bulk or bypass access controls. Final URLs below omit query strings.

| Date | Source | Ticker | Adapter | HTTP | Final URL | Observed artifact host | Outcome |
|---|---|---:|---|---:|---|---|---|
| 2026-08-02 | hose-disclosures | - | hose_disclosures | 200 | https://www.hsx.vn/vi/quy-dinh-hose/cong-bo-thong-tin | - | verified page shape |
| 2026-08-02 | ir-acb | ACB | browser_links | 200 | https://acb.com.vn/nha-dau-tu | - | verified page shape |
| 2026-08-02 | ir-bid | BID | html | 200 | https://bidv.com.vn/bidv/quan-he-nha-dau-tu/bao-cao-va-tai-lieu/baocaotaichinh/khac/name24 | - | verified page shape |
| 2026-08-02 | ir-bsr | BSR | html | 200 | https://bsr.com.vn/bao-cao-tai-chinh | - | verified page shape |
| 2026-08-02 | ir-ctg | CTG | html | 200 | https://investor.vietinbank.vn/vi/periodicreports.aspx | - | verified page shape |
| 2026-08-02 | ir-fpt | FPT | browser_links | - | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-gas | GAS | html | 200 | https://www.pvgas.com.vn/quan-he-co-%C4%91ong | - | verified page shape |
| 2026-08-02 | ir-gvr | GVR | html | 200 | https://vrg.vn/en/investor-relations/financial-statements/ | - | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-hdb | HDB | browser_links | 200 | https://hdbank.com.vn/vi/investor/thong-tin-nhadau-tu/bao-cao-tai-chinh | - | verified page shape |
| 2026-08-02 | ir-hpg | HPG | html | 200 | https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh | - | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-lpb | LPB | html | 200 | https://lpbank.com.vn/nha-dau-tu/bao-cao | - | verified page shape |
| 2026-08-02 | ir-mbb | MBB | browser_links | - | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-msn | MSN | html | 200 | https://www.masangroup.com/vi/investor-relations/ | - | verified page shape |
| 2026-08-02 | ir-mwg | MWG | browser_links | 200 | https://mwg.vn/bao-cao | - | verified page shape |
| 2026-08-02 | ir-plx | PLX | html | 200 | https://petrolimex.com.vn/bao-cao-nha-dau-tu.html | - | verified page shape |
| 2026-08-02 | ir-sab | SAB | html | - | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-shb | SHB | browser_links | 403 | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-ssb | SSB | browser_links | 200 | https://www.seabank.com.vn/nha-dau-tu/bao-cao-tai-chinh | - | verified page shape |
| 2026-08-02 | ir-ssi | SSI | browser_links | 200 | https://www.ssi.com.vn/en/investor-relation/financial-report | ssi.com.vn | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-stb | STB | html | 200 | https://www.sacombank.com.vn/trang-chu/nha-dau-tu/bao-cao.html | - | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-tcb | TCB | browser_links | 200 | https://techcombank.com/en/investors/financial-information/financial-statements-vas | - | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-tpb | TPB | html | 200 | https://tpb.vn/nha-dau-tu/bao-cao-tai-chinh | - | verified page shape |
| 2026-08-02 | ir-vcb | VCB | browser_links | 200 | https://vietcombank.com.vn/vi-VN/Nha-dau-tu | www.vietcombank.com.vn | verified page shape |
| 2026-08-02 | ir-vhm | VHM | browser_links | - | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-vib | VIB | browser_links | 200 | https://www.vib.com.vn/vn/nha-dau-tu/cong-bo-thong-tin | - | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-vic | VIC | browser_links | 403 | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-vjc-audited | VJC | html | 200 | https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-kiem-toan | - | verified page shape |
| 2026-08-02 | ir-vjc-quarterly | VJC | html | 200 | https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-quy | - | verified page shape |
| 2026-08-02 | ir-vnm | VNM | browser_links | 200 | https://www.vinamilk.com.vn/en/investor/reports/financial | - | blocked/CAPTCHA response; unverified page shape |
| 2026-08-02 | ir-vpb | VPB | browser_links | 200 | https://www.vpbank.com.vn/en/quan-he-nha- | - | verified page shape |
| 2026-08-02 | ir-vpl | VPL | browser_links | - | - | - | blocked/access denied; unverified due access outcome |
| 2026-08-02 | ir-vre | VRE | html | 200 | https://ir.vincom.com.vn/en/financial-statements-presentations/ | - | verified page shape |
