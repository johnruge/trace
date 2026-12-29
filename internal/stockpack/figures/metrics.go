package figures

import "regexp"

type kind int

const (
	flow     kind = iota // money over a period; quarters may be subtracted
	perShare             // money for each share over a period; never subtracted
	balance              // money on one day
	count                // shares on one day
)

type metric struct {
	id, label string
	kind      kind
	// The first tag with a value for the wanted period wins. Companies change tags
	// over the years, so the period is always chosen before the tag.
	tags []tagName
}

type tagName struct {
	name  string
	extra string // added to the label when this tag means something slightly different
}

// coverShares is the only tag Trace uses from outside the us-gaap group.
const coverShares = "EntityCommonStockSharesOutstanding"

const contractRevenue = "RevenueFromContractWithCustomerExcludingAssessedTax"

var metrics = []metric{
	{"revenue", "Revenue", flow, []tagName{
		{"Revenues", ""},
		// For a lender this is the total, and customer contracts are only part of it.
		{"RevenuesNetOfInterestExpense", "net of interest expense"},
		{contractRevenue, ""},
		{"RevenueFromContractWithCustomerIncludingAssessedTax", "including sales taxes"},
		{"SalesRevenueNet", ""}}},
	{"net_income", "Net income", flow, []tagName{
		{"NetIncomeLoss", ""}, {"ProfitLoss", "including minority interests"}}},
	{"eps", "Earnings per share", perShare, []tagName{
		{"EarningsPerShareDiluted", "diluted"},
		{"EarningsPerShareBasicAndDiluted", "basic and diluted"},
		{"EarningsPerShareBasic", "basic"}}},
	{"operating_income", "Operating income", flow, []tagName{{"OperatingIncomeLoss", ""}}},
	{"gross_profit", "Gross profit", flow, []tagName{{"GrossProfit", ""}}},
	{"rnd", "Research and development expense", flow, []tagName{
		{"ResearchAndDevelopmentExpense", ""},
		{"ResearchAndDevelopmentExpenseExcludingAcquiredInProcessCost", "excluding acquired projects"}}},
	{"operating_cash", "Operating cash flow", flow, []tagName{
		{"NetCashProvidedByUsedInOperatingActivities", ""},
		{"NetCashProvidedByUsedInOperatingActivitiesContinuingOperations", "continuing operations"}}},
	{"capex", "Capital expenditures (cash paid)", flow, []tagName{
		{"PaymentsToAcquirePropertyPlantAndEquipment", ""}, {"PaymentsToAcquireProductiveAssets", ""}}},
	{"cash", "Cash and cash equivalents", balance, []tagName{{"CashAndCashEquivalentsAtCarryingValue", ""}}},
	{"assets", "Total assets", balance, []tagName{{"Assets", ""}}},
	{"liabilities", "Total liabilities", balance, []tagName{{"Liabilities", ""}}},
	{"equity", "Shareholders' equity", balance, []tagName{
		{"StockholdersEquity", ""},
		{"StockholdersEquityIncludingPortionAttributableToNoncontrollingInterest", "including minority interests"}}},
	{"inventory", "Inventory", balance, []tagName{{"InventoryNet", ""}}},
	{"shares", "Shares outstanding", count, []tagName{
		{coverShares, ""}, {"CommonStockSharesOutstanding", ""}}},
}

// anchors are figures that nearly every company reports for its own year and
// quarters, so their dates show the company's calendar.
var anchors = []string{
	"NetIncomeLoss", "ProfitLoss",
	"EarningsPerShareDiluted", "EarningsPerShareBasicAndDiluted", "EarningsPerShareBasic",
	"NetCashProvidedByUsedInOperatingActivities",
}

// Metrics are the IDs that Answer knows.
var Metrics = metricIDs()

func metricIDs() []string {
	var ids []string
	for _, m := range metrics {
		ids = append(ids, m.id)
	}
	return ids
}

// Label is a metric's name for people, or nothing for an unknown ID.
func Label(metric string) string {
	m, _ := metricByID(metric)
	return m.label
}

func metricByID(id string) (metric, bool) {
	for _, m := range metrics {
		if m.id == id {
			return m, true
		}
	}
	return metric{}, false
}

// wantedTags says what kind of number each tag holds.
var wantedTags = tagKinds()

func tagKinds() map[string]kind {
	kinds := map[string]kind{}
	for _, m := range metrics {
		for _, t := range m.tags {
			kinds[t.name] = m.kind
		}
	}
	return kinds
}

var (
	moneyUnit    = regexp.MustCompile(`^[A-Z]{3}$`)
	perShareUnit = regexp.MustCompile(`^[A-Z]{3}/shares$`)
)

func (k kind) fits(unit string) bool {
	switch k {
	case perShare:
		return perShareUnit.MatchString(unit)
	case count:
		return unit == "shares"
	}
	return moneyUnit.MatchString(unit)
}
