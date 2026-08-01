# Financial Report Collection

This context defines the language used to collect and verify Vietnamese listed-company financial reports before any extraction or investment analysis occurs.

## Language

**VN30 Universe Snapshot**:
A dated set of issuers included in VN30 for a specific effective period.
_Avoid_: Current VN30 flag, top 30 companies

**Issuer**:
A legal entity whose securities are or were represented in a VN30 Universe Snapshot.
_Avoid_: Company ticker, stock

**Financial Report**:
One logical bao cao tai chinh for an issuer, fiscal period, report type, scope, and assurance level, independent of its files and publication locations.
_Avoid_: Filing, PDF, file

**Report Revision**:
A published state of a Financial Report that may correct, supplement, or replace an earlier state.
_Avoid_: Overwrite, duplicate report

**Document**:
A Vietnamese, English, or bilingual PDF or ZIP that carries one Report Revision.
_Avoid_: Financial Report, Publication

**Publication**:
Evidence that a first-party source published a Document at a particular location and time.
_Avoid_: Document, download

**Source**:
A first-party exchange, regulator, or issuer investor-relations location that publishes or identifies Documents.
_Avoid_: Aggregator, finance portal

**Coverage Gap**:
An expected Financial Report that has not been discovered or whose available Documents cannot yet be verified.
_Avoid_: Missing filing, not filed
