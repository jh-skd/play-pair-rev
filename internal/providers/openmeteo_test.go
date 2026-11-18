package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPlaceContextScoreMatchesAdministrativeArea(t *testing.T) {
	for _, test := range []struct {
		name  string
		city  string
		value []string
		want  bool
	}{
		// Latin bigrams such as "no" in "Nagano" must not pass as a match for
		// Noboribetsu; otherwise an unrelated Japanese region is accepted.
		{name: "latin bigram is not a token", city: "Noboribetsu", value: []string{"Jigokudani Monkey Park", "Nagano", "Japan"}},
		{name: "latin country substring is not a city", city: "Chenzhou", value: []string{"Zixing", "Sichuan", "China"}},
		{name: "whole latin word matches", city: "Kyoto", value: []string{"Arashiyama", "Kyoto", "Japan"}, want: true},
		{name: "chinese administrative prefix matches", city: "佛山顺德大良", value: []string{"清晖园", "佛山市", "广东省", "中国"}, want: true},
		{name: "chinese different province does not match", city: "佛山", value: []string{"清晖园", "雄安新区", "河北省", "中国"}},
	} {
		got := placeContextScore(test.city, test.value...)
		if (got > 0) != test.want {
			t.Errorf("%s: placeContextScore(%q, %v) = %d; want match=%t", test.name, test.city, test.value, got, test.want)
		}
	}
}

func TestOpenMeteoSearchDropsWrongAdministrativeArea(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"results":[
			{"id":1,"name":"Jigokudani Monkey Park","latitude":36.7328,"longitude":138.4627,"feature_code":"PPL","country_code":"JP","country":"日本","admin1":"Nagano"},
			{"id":2,"name":"Jigokudani","latitude":42.4995,"longitude":141.1475,"feature_code":"PPL","country_code":"JP","country":"日本","admin1":"Hokkaido","admin2":"Noboribetsu"}
		]}`))
	}))
	defer server.Close()
	provider := NewOpenMeteoGeocoder(server.Client())
	provider.endpoint = server.URL
	result, err := provider.Search(context.Background(), "Jigokudani", "Noboribetsu", "JP", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || result[0].ID != "open-meteo:2" {
		t.Fatalf("unexpected results: %+v", result)
	}
}
