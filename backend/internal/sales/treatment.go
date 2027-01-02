package sales

// ClassifyLineTreatment is the line tax treatment for a normal or plug-in invoice.
// mixed belongs on the header only. gst_supply and tax_treatment stay distinct:
// a non-GST line is non_gst, a nil-rated line is nil, and an exempt line is exempt.
func ClassifyLineTreatment(header string, reverse bool, gstBps int64, gstSupply string) string {
	if reverse || header == "reverse_charge" {
		return "reverse_charge"
	}
	if header == "bill_of_supply" {
		return "bill_of_supply"
	}
	if header == "exempt" {
		return "exempt"
	}
	switch gstSupply {
	case "non_gst":
		return "non_gst"
	case "nil":
		return "nil"
	case "exempt":
		return "exempt"
	}
	if gstBps == 0 {
		return "nil"
	}
	return "taxable"
}
