package guard

import (
	"strings"
	"testing"
)

const mavenRaw = `[INFO] Scanning for projects...
[INFO] ------------------------------------------------------------------------
[INFO] BUILD FAILURE
[INFO] ------------------------------------------------------------------------
[ERROR] Failed to execute goal org.apache.maven.plugins:maven-compiler-plugin:3.13.0:compile (default-compile) on project shop: Compilation failure
[ERROR] /w/src/main/java/Shop.java:[42,17] cannot find symbol
[ERROR]   symbol:   variable totalCount
[ERROR]   location: class Shop
[ERROR] /w/src/main/java/Cart.java:[8,5] cannot find symbol
[ERROR]   symbol:   class TaxTable
[ERROR]   location: class Cart
[ERROR] 2 errors
[ERROR] -> [Help 1]
[INFO] ------------------------------------------------------------------------
`

const mavenView = `Failed to execute goal org.apache.maven.plugins:maven-compiler-plugin:3.13.0:compile (default-compile) on project shop: Compilation failure
  /w/src/main/java/Shop.java:42:17: error: cannot find symbol
      symbol:   variable totalCount
      location: class Shop
  /w/src/main/java/Cart.java:8:5: error: cannot find symbol
      symbol:   class TaxTable
      location: class Cart
2 errors`

func TestSameMavenAcceptsTheReducerView(t *testing.T) {
	if !SameMaven([]byte(mavenRaw), []byte(mavenView)) {
		t.Fatal("the reducer view was rejected")
	}
	if Hides([]byte(mavenRaw), []byte(mavenView)) {
		t.Fatalf("Hides reported a loss on the reducer view: %v", Missing([]byte(mavenRaw), []byte(mavenView)))
	}
}

func TestSameMavenRejectsChanges(t *testing.T) {
	cases := map[string]string{
		"dropped finding":  strings.Replace(mavenView, "  /w/src/main/java/Cart.java:8:5: error: cannot find symbol\n      symbol:   class TaxTable\n      location: class Cart\n", "", 1),
		"changed message":  strings.Replace(mavenView, "cannot find symbol\n      symbol:   class TaxTable", "cannot resolve type\n      symbol:   class TaxTable", 1),
		"changed column":   strings.Replace(mavenView, "Cart.java:8:5:", "Cart.java:8:9:", 1),
		"dropped note":     strings.Replace(mavenView, "      location: class Cart\n", "", 1),
		"invented finding": mavenView + "\n  /w/src/main/java/Other.java:1:1: error: invented",
		"dropped summary":  strings.Replace(mavenView, "\n2 errors", "", 1),
	}
	for name, view := range cases {
		t.Run(name, func(t *testing.T) {
			if SameMaven([]byte(mavenRaw), []byte(view)) {
				t.Fatalf("a changed view was accepted")
			}
			if !Hides([]byte(mavenRaw), []byte(view)) {
				t.Fatalf("Hides did not report the loss")
			}
		})
	}
}

func TestSameMavenExpandsFoldedSpans(t *testing.T) {
	raw := strings.Join([]string{
		"[ERROR] /w/A.java:[3,1] cannot find symbol",
		"[ERROR] /w/A.java:[5,1] cannot find symbol",
		"[ERROR] /w/A.java:[7,1] cannot find symbol",
	}, "\n")
	folded := "  /w/A.java:3-7: error: cannot find symbol  (×3) [col 1] [step 2]"
	if !SameMaven([]byte(raw), []byte(folded)) {
		t.Fatal("a folded span of the exact findings was rejected")
	}
	wrongCount := "  /w/A.java:3-9: error: cannot find symbol  (×4) [col 1] [step 2]"
	if SameMaven([]byte(raw), []byte(wrongCount)) {
		t.Fatal("a span naming more occurrences than exist was accepted")
	}
}
