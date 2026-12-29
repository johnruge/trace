package sectest

// The invented filings, in the style of real ones.

func wrap(body string) string {
	return `<html><head><title>x</title></head><body><div style="display:none"><ix:header>hidden tag</ix:header></div>` +
		body + `<p>SIGNATURES</p><p>Pursuant to the requirements of the Securities Exchange Act of 1934, the registrant has duly caused this report to be signed.</p>
<script>alert("never shown")</script></body></html>`
}

const (
	recall = `<p>Item 7.01 Regulation FD Disclosure.</p>
<p>Demo Motors, Inc. is recalling about 12,000 vehicles to replace a door latch. The company does not expect the cost to be material.</p>
<p>Item 9.01 Financial Statements and Exhibits.</p><p>99.1 Press release</p>`

	cfoLeaves = `<p>Item 5.02 Departure of Directors or Certain Officers; Election of Directors; Appointment of Certain Officers; Compensatory Arrangements of Certain Officers.</p>
<p>On November 15, Dana Example, Chief Financial Officer of Demo Motors, Inc. (the &#8220;Company&#8221;), notified the Company of a decision to resign, effective at the end of the year. The resignation is not the result of any disagreement with the Company.</p>
<p>The Board of Directors appointed Robin Sample, currently Vice President, Finance, as Chief Financial Officer. Robin Sample, 44, served as Treasurer of Example Trucks from 2015 to 2019.</p>
<p>In connection with the appointment, Robin Sample will receive an annual base salary of $700,000 and a restricted stock award.</p>
<p>Item 9.01 Financial Statements and Exhibits.</p><p>99.1 Press release</p>`

	award = `<p>Item 5.02 Departure of Directors or Certain Officers; Election of Directors; Appointment of Certain Officers; Compensatory Arrangements of Certain Officers.</p>
<p>(e) The Compensation Committee, appointed by the Board, granted the Chief Executive Officer 1,000 shares of restricted stock. The award vests in full if the Chief Executive Officer is terminated without cause.</p>`

	breach = `<p>Item 1.05 Material Cybersecurity Incidents.</p>
<p>On August 17, the Company learned that an unauthorized party had gained access to a system holding dealer records. The Company shut the system down and told law enforcement.</p>`

	oldCEO = `<p>Item 5.02 Departure of Directors or Certain Officers; Election of Directors; Appointment of Certain Officers; Compensatory Arrangements of Certain Officers.</p>
<p>As previously reported, Alex Placeholder retired as Chief Executive Officer. This amendment gives the terms of the consulting agreement.</p>`

	results = `<p>Item 2.02 Results of Operations and Financial Condition.</p>
<p>Demo Motors
issued a press&nbsp;release with its quarterly results, attached as Exhibit 99.1.</p>
<p>Item 9.01 Financial Statements and Exhibits.</p><p>99.1 Press release</p>`

	release = `<p>Demo Motors lowers its full-year forecast</p>
<table><tr><td><p>Revenue</p></td><td>$</td><td>4.1 billion</td></tr><tr><td>Deliveries</td><td></td><td>81,000</td></tr></table>
<p>&#8220;Demand was weaker than we planned for,&#8221; said the chief executive.</p>`

	announcement = `<p>Demo Motors reports results for the quarter ended PERIOD</p>
<p>Demo Motors, Inc. today announced:</p>
<p>&#8226; Revenue of $REVENUE million</p><p>&#8226; Net income of $INCOME million, or $EPS per diluted share</p>
<p>&#8220;Demand was weaker than we planned for,&#8221; said the chief executive.</p>
<p>Outlook</p><p>Demo Motors now expects to deliver about 300,000 vans this year, and lowers its full-year forecast.</p>
<p>Consolidated Statements of Income (in millions, except per share amounts)</p>
<table><tr><td></td><td colspan="2">Three Months Ended DAY,</td></tr><tr><td></td><td>YEAR</td><td>BEFORE</td></tr>
<tr><td>Total revenue</td><td>$ REVENUE</td><td>$ REVENUE_BEFORE</td></tr>
<tr><td>Net income</td><td>$ INCOME</td><td>$ INCOME_BEFORE</td></tr>
<tr><td>Earnings per share:</td><td></td><td></td></tr>
<tr><td>Diluted</td><td>$ EPS</td><td>$ EPS_BEFORE</td></tr></table>`

	annual = `<p>FORM 10-K</p><p>For the fiscal year ended PERIOD</p>
<table><tr><td>Item 1.</td><td>Business</td><td>3</td></tr><tr><td>Item 1A.</td><td>Risk Factors</td><td>9</td></tr>
<tr><td>Item 3.</td><td>Legal Proceedings</td><td>21</td></tr><tr><td>Item 7.</td><td>Management&#8217;s Discussion</td><td>24</td></tr></table>
<p>PART I</p><p>Item 1. Business</p>
<p>Demo Motors, Inc. designs and sells electric delivery vans to parcel companies. It has two factories and about 9,000 employees.</p>
<p>Item 1A. Risk Factors</p>
<p>You should consider these risks before investing in our stock.</p>
<p>We depend on a small number of suppliers. Our battery cells come from two suppliers, and an interruption in our supply chain could stop production. We have no long-term contract with either.</p>
<p>New tariffs could raise our costs. We import about a third of our parts, and may not be able to pass higher costs on to customers.</p>
<p>A failure of our information systems could harm us. We rely on software from others.</p>
<p>Item 3. Legal Proceedings</p>
<p>In May, a former dealer filed a complaint against the Company in state court over the end of its dealer agreement. The Company believes the lawsuit has no merit.</p>
<p>PART II</p><p>Item 7. Management&#8217;s Discussion and Analysis of Financial Condition and Results of Operations</p>
<p>Revenue rose because we delivered more vans, partly offset by lower prices. Gross margin was 18%.</p>
<table><tr><td></td><td>This year</td><td>Last year</td></tr><tr><td>Vans</td><td>$ 14,000</td><td>$ 12,500</td></tr><tr><td>Services</td><td></td><td>$ 900</td></tr></table>`

	quarterly = `<p>FORM 10-Q</p><p>For the quarterly period ended PERIOD</p>
<p>PART I. FINANCIAL INFORMATION</p><p>Item 1. Financial Statements</p>
<table><tr><td>Total revenues</td><td>$ 4,100</td><td>$ 3,500</td></tr><tr><td>Net income</td><td>210</td><td>(35)</td></tr></table>
<p>Item 2. Management&#8217;s Discussion and Analysis of Financial Condition and Results of Operations</p>
<p>Deliveries rose to 81,000 vans. Tariffs added about $40 million to the cost of parts in the quarter.</p>
<p>PART II. OTHER INFORMATION</p><p>Item 1. Legal Proceedings</p><p>There were no important changes to the legal proceedings in our last annual report.</p>
<p>Item 1A. Risk Factors</p><p>There were no important changes to the risk factors in our last annual report.</p>`
)
