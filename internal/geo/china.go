package geo

import "math"

// Amap serves GCJ-02 coordinates while Leaflet and the OSM/Esri tiles use
// WGS-84. Converting on the adapter boundary keeps stored coordinates in one
// system and stops China markers from drifting a few hundred metres.
const (
	gcjA  = 6378245.0
	gcjEE = 0.00669342162296594323
)

func outOfChina(point Coordinate) bool {
	return point.Longitude < 72.004 || point.Longitude > 137.8347 ||
		point.Latitude < 0.8293 || point.Latitude > 55.8271
}

func transformLatitude(x, y float64) float64 {
	value := -100.0 + 2.0*x + 3.0*y + 0.2*y*y + 0.1*x*y + 0.2*math.Sqrt(math.Abs(x))
	value += (20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0 / 3.0
	value += (20.0*math.Sin(y*math.Pi) + 40.0*math.Sin(y/3.0*math.Pi)) * 2.0 / 3.0
	value += (160.0*math.Sin(y/12.0*math.Pi) + 320*math.Sin(y*math.Pi/30.0)) * 2.0 / 3.0
	return value
}

func transformLongitude(x, y float64) float64 {
	value := 300.0 + x + 2.0*y + 0.1*x*x + 0.1*x*y + 0.1*math.Sqrt(math.Abs(x))
	value += (20.0*math.Sin(6.0*x*math.Pi) + 20.0*math.Sin(2.0*x*math.Pi)) * 2.0 / 3.0
	value += (20.0*math.Sin(x*math.Pi) + 40.0*math.Sin(x/3.0*math.Pi)) * 2.0 / 3.0
	value += (150.0*math.Sin(x/12.0*math.Pi) + 300.0*math.Sin(x/30.0*math.Pi)) * 2.0 / 3.0
	return value
}

func gcjDelta(point Coordinate) Coordinate {
	radians := point.Latitude / 180.0 * math.Pi
	magic := 1 - gcjEE*math.Sin(radians)*math.Sin(radians)
	sqrtMagic := math.Sqrt(magic)
	dLatitude := transformLatitude(point.Longitude-105.0, point.Latitude-35.0) * 180.0 /
		((gcjA * (1 - gcjEE)) / (magic * sqrtMagic) * math.Pi)
	dLongitude := transformLongitude(point.Longitude-105.0, point.Latitude-35.0) * 180.0 /
		(gcjA / sqrtMagic * math.Cos(radians) * math.Pi)
	return Coordinate{Longitude: dLongitude, Latitude: dLatitude}
}

// WGS84ToGCJ02 converts a GPS coordinate into the datum Amap consumes.
func WGS84ToGCJ02(point Coordinate) Coordinate {
	if outOfChina(point) {
		return point
	}
	delta := gcjDelta(point)
	return Coordinate{Longitude: point.Longitude + delta.Longitude, Latitude: point.Latitude + delta.Latitude}
}

// GCJ02ToWGS84 converts an Amap coordinate back to the GPS datum used by the
// Leaflet map, the global geocoders and persisted place records.
func GCJ02ToWGS84(point Coordinate) Coordinate {
	if outOfChina(point) {
		return point
	}
	// The forward transform is not analytically invertible; two refinement
	// steps bring the residual below a metre for China.
	result := point
	for range 2 {
		guess := WGS84ToGCJ02(result)
		result.Longitude -= guess.Longitude - point.Longitude
		result.Latitude -= guess.Latitude - point.Latitude
	}
	return result
}
